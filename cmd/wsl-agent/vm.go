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
	v.Net = traffic(s.file(s.root + "/net/dev"))
	agentproto.Write(s.out, &v)
	if s.oomKills != unknown && v.OOMKills > s.oomKills {
		for _, m := range victims(kernelLog(), int(v.OOMKills-s.oomKills)) {
			agentproto.Write(s.out, m)
		}
	}
	s.oomKills = v.OOMKills
}

// traffic adds up what the network adapters have received and sent. There is
// one, or one for each of those of Windows if WSL mirrors them.
func traffic(devices []byte) (sum uint64) {
	for _, line := range lines(devices) {
		name, counters, _ := bytes.Cut(bytes.TrimSpace(line), []byte{':'})
		if f := bytes.Fields(counters); len(f) > 8 && bytes.HasPrefix(name, []byte("eth")) {
			sum += number(f[0]) + number(f[8])
		}
	}
	return sum
}

// kernelLog returns the last messages of the kernel.
func kernelLog() []byte {
	const readAll, bufferSize = 3, 10 // actions of syslog(2)
	size, _ := syscall.Klogctl(bufferSize, nil)
	if size <= 0 || size > 16<<20 {
		size = 1 << 20
	}
	log := make([]byte, size)
	length, _ := syscall.Klogctl(readAll, log)
	return log[:max(0, length)]
}

var killed = regexp.MustCompile(`(?m)^(.*)Killed process \d+ \((.*?)\) total-vm:.*?anon-rss:(\d+)kB`)

// victims looks at the last n processes that the kernel has stopped to get
// memory back, and returns those for which the whole VM had run out of it. For
// the others only a container had reached its own limit.
func victims(log []byte, n int) (kills []agentproto.OOM) {
	found := killed.FindAllSubmatch(log, -1)
	if len(found) == 0 { // other messages have pushed them out
		return []agentproto.OOM{{Name: "a process"}}
	}
	for _, m := range found[max(0, len(found)-n):] {
		if !bytes.Contains(m[1], []byte("Memory cgroup")) {
			kills = append(kills, agentproto.OOM{Name: redact.Clip(string(m[2]), 40), Mem: number(m[3])})
		}
	}
	return kills
}
