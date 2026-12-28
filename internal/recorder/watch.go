//go:build windows

package recorder

import (
	"cmp"
	"fmt"
	"log"
	"maps"
	"math"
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

// topGPU finds out who uses the GPU most. Of WSL only the sum is known, which is
// a row of its own in the table.
func (r *Recorder) topGPU() (key, name string) {
	if r.vmUp && r.windows.OtherGPU > r.windows.GPU.Used/2 {
		return madeUp + "wslgpu", "WSL"
	}
	return r.top(byGPU)()
}

func byCPU(p *process.Proc) uint64  { return p.Now.CPU }
func byDisk(p *process.Proc) uint64 { return p.Now.Disk }
func byNet(p *process.Proc) uint64  { return p.Now.Net }
func byGPU(p *process.Proc) uint64  { return p.Now.GPU }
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
	r.events.feed(busyGPU, at, length, l.gpu*100, r.topGPU)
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
	r.watchFree(total-min(used, total), now)
}

// watchFree warns when WSL has less memory left than the person wants, and
// again each time when only half as much is left. While nothing changes it
// does not repeat itself, because some PCs are always short of memory.
func (r *Recorder) watchFree(kb uint64, now time.Time) {
	const enough, most = 1.25, 4
	left, limit := gigabytes(kb), r.settings.WarnFreeGB
	if !r.settings.WarnFree || left >= limit*enough {
		r.shortage = 0
		return
	}
	worth := r.shortage
	for worth < most && left < math.Ldexp(limit, -worth) {
		worth++
	}
	if worth > r.shortage &&
		r.warn(now, fmt.Sprint("free ", worth), 10*time.Minute, "WSL has "+sizeText(kb)+" of memory left", "Using the most: "+r.topMemory(3)) {
		r.shortage = worth
	}
}

func (r *Recorder) ranOut(m agentproto.OOM, now time.Time) {
	stopped := process.LinuxProgram(m.Name)
	r.events.happened(outOfMem, now.UnixMilli(), gigabytes(m.Mem), "WSL out of memory, stopped "+stopped, r.top(insideWSL(byMem)))
	r.warn(now, "oom", time.Minute, "WSL ran out of memory", "Linux stopped "+stopped+". Using the most: "+r.topMemory(3))
}

func (r *Recorder) guardActed(m agentproto.Guarded, now time.Time) {
	text := fmt.Sprintf("Guard stopped Chrome in WSL (%d processes)", m.Count)
	r.events.happened(guarded, now.UnixMilli(), float64(m.Count), text, nil)
	r.warn(now, "guard", time.Minute, "WSL was almost out of memory", text+".")
}

// memoryUse is what every owner uses at a moment, by source and owner. A
// distro that is not connected is missing in it.
type memoryUse map[string]map[string]ownerMemory

type ownerMemory struct {
	name string
	kb   uint64
}

func (r *Recorder) memoryUse() memoryUse {
	use := memoryUse{}
	for p := range r.running() {
		if p.Owner == process.OwnerVM {
			continue
		}
		if use[p.Source] == nil {
			use[p.Source] = map[string]ownerMemory{}
		}
		m := use[p.Source][p.Owner]
		if m.name == "" {
			m.name, _ = r.names.owner(p.Source, &p.Def)
		}
		m.kb += p.Mem
		use[p.Source][p.Owner] = m
	}
	return use
}

// topMemory names the n largest owners inside WSL.
func (r *Recorder) topMemory(n int) string {
	var list []ownerMemory
	for source, owners := range r.memoryUse() {
		if source != history.Windows {
			list = slices.AppendSeq(list, maps.Values(owners))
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
	at  time.Time
	use memoryUse
}

const growthWindow = 10 * time.Minute

// lowest returns the least memory that an owner has used, given what it uses
// now.
func (g growth) lowest(source, owner string, now uint64) uint64 {
	for _, before := range g {
		// What a distro used while it was not connected is unknown, not nothing.
		if owners, connected := before.use[source]; connected {
			now = min(now, owners[owner].kb)
		}
	}
	return now
}

// moved notes that p belongs to another owner now. That one has not grown by
// what p had before.
func (g growth) moved(p *process.Proc) {
	for _, before := range g {
		if owners, connected := before.use[p.Source]; connected {
			m := owners[p.Owner]
			m.kb += p.Mem
			owners[p.Owner] = m
		}
	}
}

// watchGrowth finds owners that use much more memory than a while ago.
func (r *Recorder) watchGrowth(now time.Time) {
	for len(r.growth) > 0 && now.Sub(r.growth[0].at) > growthWindow {
		r.growth = r.growth[1:]
	}
	use := r.memoryUse()
	for source, owners := range use {
		for owner, m := range owners {
			lowest := r.growth.lowest(source, owner, m.kb)
			if gigabytes(m.kb-lowest) < r.settings.WarnGrowthGB {
				continue
			}
			key := ownerKey(source, &history.Def{Owner: owner})
			r.events.grew(now.UnixMilli(), key, m.name, gigabytes(m.kb))
			if r.settings.WarnGrowth {
				r.warn(now, "growth "+key, 30*time.Minute, m.name+" grew by "+sizeText(m.kb-lowest),
					"It now uses "+sizeText(m.kb)+", up from "+sizeText(lowest)+" in the last 10 minutes.")
			}
		}
	}
	r.growth = append(r.growth, struct {
		at  time.Time
		use memoryUse
	}{now, use})
}

// warnings holds those that must not come again for a while.
type warnings map[string]given

type given struct {
	at    time.Time
	quiet time.Duration
}

// warn shows a notification, unless the same one came less than quiet ago; then
// it returns false. The key starts with its kind, which is all that the log
// gets: names are private.
func (r *Recorder) warn(now time.Time, key string, quiet time.Duration, title, text string) bool {
	for k, last := range r.warnings {
		if now.Sub(last.at).Abs() >= last.quiet {
			delete(r.warnings, k)
		}
	}
	if _, again := r.warnings[key]; again {
		return false
	}
	r.warnings[key] = given{now, quiet}
	kind, _, _ := strings.Cut(key, " ")
	log.Printf("warning: %s", kind)
	if r.cfg.Warn != nil {
		go r.cfg.Warn(title, text)
	}
	return true
}
