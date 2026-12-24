//go:build windows

package recorder

import (
	"cmp"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
)

// This file decides what is worth an event or a warning. r.mu is held in all
// of it.

func gigabytes(kb uint64) float64 { return float64(kb) / kbPerGB }

func sizeText(kb uint64) string { return fmt.Sprintf("%.1f GB", gigabytes(kb)) }

// top finds the owner with the highest sum of value per ms.
func (r *Recorder) top(value func(*process.Proc) uint64) culprit {
	return func() (key, name string) {
		sums := map[string]float64{}
		var best *process.Proc
		for p, length := range r.running() {
			v := value(p)
			if v == 0 {
				continue
			}
			k := ownerKey(p.Source, &p.Def)
			if sums[k] += float64(v) / float64(length); sums[k] > sums[key] {
				key, best = k, p
			}
		}
		if best == nil {
			return "", ""
		}
		name, _ = r.names.owner(best.Source, &best.Def)
		return key, name
	}
}

func byCPU(p *process.Proc) uint64  { return p.Now.CPU }
func byDisk(p *process.Proc) uint64 { return p.Now.Disk }
func byNet(p *process.Proc) uint64  { return p.Now.Net }
func byMem(p *process.Proc) uint64  { return p.Mem }
func bySwap(p *process.Proc) uint64 { return p.Swap }

func insideWSL(value func(*process.Proc) uint64) func(*process.Proc) uint64 {
	return func(p *process.Proc) uint64 {
		if p.Source == history.Windows {
			return 0
		}
		return value(p)
	}
}

// watchWindows looks at the last sample of the whole PC, and at whether WSL
// still answers.
func (r *Recorder) watchWindows(now time.Time) {
	at, length, l := r.last, r.windows.Length, r.pcLoad()
	r.events.setNetwork(r.settings.NetMbps)
	r.events.feed(busyCPU, at, length, l.cpu*100, r.top(byCPU))
	r.events.feed(busyDisk, at, length, l.diskMB, r.top(byDisk))
	r.events.feed(busyNet, at, length, l.netMb, r.top(byNet))
	if d := r.reporter(); d != nil && d.last != 0 {
		r.events.feed(vmStalled, at, length, now.Sub(d.heard).Seconds(), r.top(insideWSL(byCPU)))
	} else {
		r.events.end(vmStalled, at)
	}
}

// watchVM looks at the last sample of the WSL virtual machine.
func (r *Recorder) watchVM(d *Distro, now time.Time) {
	used, total := d.totals[history.VMMem], max(1, d.totals[history.VMMemTotal])
	r.events.feed(vmFull, d.last, d.length, float64(used)*100/float64(total), r.top(insideWSL(byMem)))
	r.events.feed(swapping, d.last, d.length, float64(d.totals[history.VMSwapIO])/1000/float64(d.length), r.top(insideWSL(bySwap)))
	if free := total - min(used, total); r.settings.WarnFree && gigabytes(free) < r.settings.WarnFreeGB {
		r.warn(now, "free", 10*time.Minute, "WSL has "+sizeText(free)+" of memory left", "Using the most: "+r.topMemory(3))
	}
}

func (r *Recorder) ranOut(m agentproto.OOM, now time.Time) {
	const mbPerGB = 1024
	r.events.happened(outOfMem, now.UnixMilli(), float64(m.Mem)/mbPerGB, "WSL out of memory, stopped "+m.Name, r.top(insideWSL(byMem)))
	r.warn(now, "oom", time.Minute, "WSL ran out of memory", "Linux stopped "+m.Name+". Using the most: "+r.topMemory(3))
}

func (r *Recorder) guardActed(m agentproto.Guarded, now time.Time) {
	text := fmt.Sprintf("Guard stopped Chrome in WSL (%d processes)", m.Count)
	r.events.happened(guarded, now.UnixMilli(), float64(m.Count), text, nil)
	r.warn(now, "guard", time.Minute, "WSL was almost out of memory", text+".")
}

// ownerMemory is what one owner uses at a moment.
type ownerMemory struct {
	name string
	kb   uint64
}

// memoryByOwner adds up the memory of every owner, on both sides.
func (r *Recorder) memoryByOwner() map[string]ownerMemory {
	sums := map[string]ownerMemory{}
	for p := range r.running() {
		if p.Owner == process.OwnerVM {
			continue
		}
		key := ownerKey(p.Source, &p.Def)
		m := sums[key]
		if m.name == "" {
			m.name, _ = r.names.owner(p.Source, &p.Def)
		}
		m.kb += p.Mem
		sums[key] = m
	}
	return sums
}

// topMemory names the n largest owners inside WSL.
func (r *Recorder) topMemory(n int) string {
	var list []ownerMemory
	for key, m := range r.memoryByOwner() {
		if !strings.HasPrefix(key, history.Windows+keySeparator) {
			list = append(list, m)
		}
	}
	slices.SortFunc(list, func(a, b ownerMemory) int { return cmp.Compare(b.kb, a.kb) })
	var parts []string
	for _, m := range list[:min(n, len(list))] {
		parts = append(parts, m.name+" "+sizeText(m.kb))
	}
	return strings.Join(parts, ", ")
}

// growth remembers who used how much in the last ten minutes.
type growth []struct {
	at     time.Time
	memory map[string]ownerMemory
}

const growthWindow = 10 * time.Minute

// watchGrowth finds owners that use much more memory than a while ago.
func (r *Recorder) watchGrowth(now time.Time) {
	const settled = 3 // samples; while programs are still being found, everything grows
	memory := r.memoryByOwner()
	for len(r.growth) > 0 && now.Sub(r.growth[0].at) > growthWindow {
		r.growth = r.growth[1:]
	}
	if len(r.growth) >= settled {
		for key, m := range memory {
			lowest := m.kb
			for _, before := range r.growth {
				lowest = min(lowest, before.memory[key].kb)
			}
			if gigabytes(m.kb-lowest) < r.settings.WarnGrowthGB {
				continue
			}
			r.events.grew(now.UnixMilli(), key, m.name, gigabytes(m.kb))
			if r.settings.WarnGrowth {
				r.warn(now, "growth "+key, 30*time.Minute, m.name+" grew by "+sizeText(m.kb-lowest),
					"It now uses "+sizeText(m.kb)+", up from "+sizeText(lowest)+" in the last 10 minutes.")
			}
		}
	}
	r.growth = append(r.growth, struct {
		at     time.Time
		memory map[string]ownerMemory
	}{now, memory})
}

// warnings holds when each warning was last given.
type warnings map[string]time.Time

// warn shows a notification, unless the same one came less than quiet ago.
func (r *Recorder) warn(now time.Time, key string, quiet time.Duration, title, text string) {
	if last, ok := r.warnings[key]; ok && now.Sub(last) < quiet {
		return
	}
	r.warnings[key] = now
	log.Printf("warning: %s: %s", title, text)
	if r.cfg.Warn != nil {
		go r.cfg.Warn(title, text)
	}
}
