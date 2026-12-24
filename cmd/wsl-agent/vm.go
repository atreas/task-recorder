//go:build linux

package main

import (
	"bytes"
	"regexp"
	"runtime"
	"syscall"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/redact"
)

// vm sends the counters of the whole virtual machine.
func (s *sampler) vm() {
	const sector = 512
	var v agentproto.VM
	v.Threads = uint64(runtime.NumCPU())
	cpu, _, _ := bytes.Cut(s.file(s.root+"/stat"), []byte{'\n'})
	if f := bytes.Fields(cpu); len(f) > 7 { // cpu user nice system idle iowait irq softirq
		for _, i := range []int{1, 2, 3, 6, 7} {
			v.CPU += number(f[i]) * usPerClockTick
		}
	}
	mem := s.file(s.root + "/meminfo")
	v.MemTotal, v.SwapTotal = value(mem, "MemTotal"), value(mem, "SwapTotal")
	v.MemUsed, v.SwapUsed = v.MemTotal-value(mem, "MemAvailable"), v.SwapTotal-value(mem, "SwapFree")
	stat := s.file(s.root + "/vmstat")
	v.SwapIO = (value(stat, "\npswpin") + value(stat, "\npswpout")) * pageKB * 1024
	v.OOMKills = value(stat, "\noom_kill")
	for _, line := range lines(s.file(s.root + "/diskstats")) {
		if f := bytes.Fields(line); len(f) > 9 && len(f[2]) == 3 && bytes.HasPrefix(f[2], []byte("sd")) { // whole disks
			v.Disk += (number(f[5]) + number(f[9])) * sector
		}
	}
	for _, line := range lines(s.file(s.root + "/net/dev")) {
		if rest, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("eth0:")); ok {
			if f := bytes.Fields(rest); len(f) > 8 {
				v.Net = number(f[0]) + number(f[8])
			}
		}
	}
	agentproto.Write(s.out, &v)
	if s.oomKills != unknown && v.OOMKills > s.oomKills {
		for _, m := range lastKills(int(v.OOMKills - s.oomKills)) {
			agentproto.Write(s.out, m)
		}
	}
	s.oomKills = v.OOMKills
}

var killed = regexp.MustCompile(`Killed process \d+ \(([^)]*)\).*?anon-rss:(\d+)kB`)

// lastKills finds the last n victims of the OOM killer in the kernel's log.
func lastKills(n int) []agentproto.OOM {
	const readAll, bufferSize = 3, 10 // actions of syslog(2)
	size, _ := syscall.Klogctl(bufferSize, nil)
	if size <= 0 || size > 16<<20 {
		size = 1 << 20
	}
	log := make([]byte, size)
	length, _ := syscall.Klogctl(readAll, log)
	found := killed.FindAllSubmatch(log[:max(0, length)], -1)
	if len(found) == 0 {
		return []agentproto.OOM{{Name: "a process"}}
	}
	var kills []agentproto.OOM
	for _, m := range found[max(0, len(found)-n):] {
		kills = append(kills, agentproto.OOM{Name: redact.Clip(string(m[1]), 40), Mem: number(m[2])})
	}
	return kills
}
