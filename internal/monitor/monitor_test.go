package monitor

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const static = `@@NLR static
pid 900
uname Linux 6.1.0-18-amd64 x86_64
host web-1
os Debian GNU/Linux 12 (bookworm)
cpu  Intel(R) Xeon(R)   Platinum 8269CY CPU @ 2.50GHz
ncpu 2
tick 100
page 4096
user root
@@NLR ready
`

func snap(up string, cpu, c0, c1 string, rx, tx string, bashTicks string) string {
	return `@@NLR begin
@stat
cpu  ` + cpu + `
cpu0 ` + c0 + `
cpu1 ` + c1 + `
@mem
MemTotal:        4000000 kB
MemFree:          500000 kB
MemAvailable:    3000000 kB
Buffers:          100000 kB
Cached:          1900000 kB
SwapTotal:       1000000 kB
SwapFree:         750000 kB
SReclaimable:     200000 kB
@load
0.52 0.40 0.31 1/203 4242
@uptime
` + up + ` 99999.00
@net
Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 1000 10 0 0 0 0 0 0 1000 10 0 0 0 0 0 0
  eth0: ` + rx + ` 50 0 0 0 0 0 0 ` + tx + ` 40 0 0 0 0 0 0
docker0: 5 1 0 0 0 0 0 0 5 1 0 0 0 0 0 0
@df
Filesystem     1024-blocks     Used Available Capacity Mounted on
udev               2000000        0   2000000       0% /dev
/dev/vda1         41152736 20576368  18463696      53% /
tmpfs               400000      600    399400       1% /run
/dev/vdb1        103081248 51540624  46281200      53% /data disk
/dev/loop0           56000    56000         0     100% /snap/core
@proc
1 0 0 -1 50 50 2500 systemd
700 1 0 -1 5 5 1500 sshd
800 700 0 -1 1 1 1600 sshd
801 800 34816 850 ` + bashTicks + ` 0 1000 bash
850 801 34816 850 10 0 500 my (weird) proc
900 800 0 -1 0 0 200 sh
@cwd
/var/www
@@NLR end
`
}

func TestParser(t *testing.T) {
	p := NewParser()
	var got []*Snapshot
	feed := func(s string) {
		for _, l := range strings.Split(s, "\n") {
			if sn, ok := p.Feed(l); ok {
				got = append(got, sn)
			}
		}
	}
	feed(static)
	if !p.Ready || p.Static.Host != "web-1" || p.Static.NCPU != 2 || p.Static.Kernel != "Linux 6.1.0-18-amd64 x86_64" {
		t.Fatalf("static: %+v", p.Static)
	}
	if p.Static.CPUModel != "Intel(R) Xeon(R) Platinum 8269CY CPU @ 2.50GHz" || p.Static.OS != "Debian GNU/Linux 12 (bookworm)" {
		t.Fatalf("static: %+v", p.Static)
	}
	feed(snap("1000.00", "100 0 100 800 0 0 0 0 0 0", "50 0 50 400 0 0 0 0", "50 0 50 400 0 0 0 0", "10000", "20000", "100"))
	feed(snap("1002.00", "150 0 150 900 0 0 0 0 0 0", "90 0 90 420 0 0 0 0", "60 0 60 480 0 0 0 0", "12048", "20000", "300"))
	if len(got) != 2 {
		t.Fatalf("snapshots: %d", len(got))
	}
	s := got[1]
	near := func(name string, a, b float64) {
		t.Helper()
		if math.Abs(a-b) > 0.01 {
			t.Fatalf("%s = %v, want %v", name, a, b)
		}
	}
	if !s.Supported {
		t.Fatal("should be supported")
	}
	near("cpu", s.CPU, 50)
	near("core0", s.Cores[0], 80)
	near("core1", s.Cores[1], 20)
	if s.MemTotal != 4000000*1024 || s.MemUsed != 1000000*1024 || s.MemCache != 2200000*1024 {
		t.Fatalf("mem: %+v", s)
	}
	if s.SwapUsed != 250000*1024 {
		t.Fatalf("swap: %d", s.SwapUsed)
	}
	near("load", s.Load[1], 0.40)
	near("rx", s.RxRate, 1024)
	near("tx", s.TxRate, 0)
	if len(s.Ifaces) != 1 || s.Ifaces[0].Name != "eth0" {
		t.Fatalf("ifaces: %+v", s.Ifaces)
	}
	if len(s.Disks) != 2 || s.Disks[0].Mount != "/" || s.Disks[1].Mount != "/data disk" || s.Disks[0].Total != 41152736*1024 {
		t.Fatalf("disks: %+v", s.Disks)
	}
	if s.ProcCount != 6 {
		t.Fatalf("procs: %d", s.ProcCount)
	}
	var bash, weird *Proc
	for i := range s.Procs {
		switch s.Procs[i].PID {
		case 801:
			bash = &s.Procs[i]
		case 850:
			weird = &s.Procs[i]
		}
	}
	near("bash cpu", bash.CPU, 100)
	if bash.Mem != 1000*4096 || weird.Name != "my (weird) proc" {
		t.Fatalf("procs: %+v %+v", bash, weird)
	}
	if s.Cwd != "/var/www" {
		t.Fatalf("cwd: %q", s.Cwd)
	}
	// The shell is 801 (sibling of our sh with a tty); its foreground job is 850.
	if p.TickLine() != "- 850 801\n" {
		t.Fatalf("tick: %q", p.TickLine())
	}
}

func TestUnsupported(t *testing.T) {
	p := NewParser()
	var last *Snapshot
	for _, l := range strings.Split("@@NLR static\npid 5\n@@NLR ready\n@@NLR begin\n@stat\n@mem\n@load\n@uptime\n@net\n@df\n@proc\n@cwd\n@@NLR end\n", "\n") {
		if s, ok := p.Feed(l); ok {
			last = s
		}
	}
	if last == nil || last.Supported {
		t.Fatalf("got %+v", last)
	}
}

func TestMarkerFindsShell(t *testing.T) {
	p := NewParser()
	p.Marker = "abc123"
	if got := p.TickLine(); got != "abc123\n" {
		t.Fatalf("tick: %q", got)
	}
	// The shell (300) is not a sibling of the monitor's sh here, so only
	// the marker can find it; its child 301 carries the marker too and
	// is the foreground job.
	in := "@@NLR static\npid 900\n@@NLR ready\n@@NLR begin\n@stat\ncpu 1 0 1 8 0 0 0 0 0 0\n@proc\n" +
		"1 0 0 -1 1 1 100 systemd\n" +
		"200 1 0 -1 1 1 100 sshd-session\n" +
		"300 200 34816 301 1 1 100 bash\n" +
		"301 300 34816 301 1 1 100 vim\n" +
		"900 1 0 -1 1 1 100 sh\n" +
		"@env\n/proc/300/environ\n/proc/301/environ\n@cwd\n@@NLR end\n"
	for _, l := range strings.Split(in, "\n") {
		p.Feed(l)
	}
	if got := p.TickLine(); got != "abc123 301 300\n" {
		t.Fatalf("tick: %q", got)
	}
	p.Marker = "bad marker; rm -rf /"
	if got := p.TickLine(); got != "- 301 300\n" {
		t.Fatalf("unsafe marker passed through: %q", got)
	}
}

func TestScriptFollowsMultiplexers(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("requires sh to run the remote monitor script")
	}
	dir := t.TempDir()
	fixtures := map[string]string{
		"proc/11/comm":    "tmux: client\n",
		"proc/11/cmdline": "tmux\x00-f\x00config file\x00-Lproject name\x00attach\x00",
		"proc/11/environ": "TMUX_TMPDIR=/tmp/project files\x00",
		"proc/12/comm":    "tmux: client\n",
		"proc/12/cmdline": "tmux: client (/tmp/other socket)\x00",
		"proc/12/environ": "",
		"proc/13/comm":    "bash\n",
		"proc/14/comm":    "tmux\n",
		"proc/14/cmdline": "tmux\x00attach\x00",
		"proc/14/environ": "",
		"proc/15/comm":    "tmate: client\n",
		"proc/15/cmdline": "tmate\x00-a\x00authorized keys\x00-S\x00/tmp/share socket\x00attach\x00",
		"proc/15/environ": "",
		"proc/16/comm":    "zellij\n",
		"proc/17/comm":    "screen\n",
		"bin/df":          "#!/bin/sh\nexit 0\n",
		"bin/tmux": `#!/bin/sh
case "$1" in
    -L) [ "$2" = "project name" ] && [ "$TMUX_TMPDIR" = "/tmp/project files" ] || exit 1; shift 2; pid=11 ;;
    -S) [ "$2" = "/tmp/other socket" ] || exit 1; shift 2; pid=12 ;;
    *) pid=14 ;;
esac
[ "$1" = -u ] && [ "$2" = list-clients ] && [ "$3" = -F ] || exit 1
[ "$4" = '#{client_pid} #{pane_current_path}' ] || exit 1
printf '%s\n' '111 /other client'
case "$pid" in
    11) printf '%s\n' '11 /srv/项目文件' ;;
    12) printf '%s\n' '12 /srv/active pane' ;;
esac
`,
		"bin/tmate": `#!/bin/sh
[ "$1" = -S ] && [ "$2" = "/tmp/share socket" ] || exit 1
[ "$3" = -u ] && [ "$4" = list-clients ] && [ "$5" = -F ] || exit 1
[ "$6" = '#{client_pid} #{pane_current_path}' ] || exit 1
printf '%s\n' '151 /other client' '15 /srv/shared pane'
`,
	}
	for name, contents := range fixtures {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, pid := range []string{"13", "16", "17"} {
		if err := os.Mkdir(filepath.Join(dir, "proc", pid, "cwd"), 0755); err != nil {
			t.Fatal(err)
		}
	}

	// The synthetic proc files let the full remote script run without an SSH
	// server or a host tmux session.
	script := strings.ReplaceAll(Script, "/proc/", "./proc/")
	cmd := exec.Command(sh)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader("PATH=\"$PWD/bin:$PATH\"\n" + script + "- 11 13\n- 12 13\n- 14 13\n- 15 13\n- 16 13\n- 17 13\n- 13\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run monitor: %v\n%s", err, out)
	}
	p := NewParser()
	var dirs []string
	for _, line := range strings.Split(string(out), "\n") {
		if snap, ok := p.Feed(line); ok {
			dirs = append(dirs, snap.Cwd)
		}
	}
	if len(dirs) != 7 || dirs[0] != "/srv/项目文件" || dirs[1] != "/srv/active pane" || dirs[2] != "" ||
		dirs[3] != "/srv/shared pane" || dirs[4] != "" || dirs[5] != "" || !strings.HasSuffix(dirs[6], "/proc/13/cwd") {
		t.Fatalf("unexpected working directories: %q\n%s", dirs, out)
	}
}

func TestIgnoreOuterCwdOnEnteringReportingMultiplexer(t *testing.T) {
	for _, mux := range []string{"zellij", "screen", "SCREEN"} {
		t.Run(mux, func(t *testing.T) {
			p := NewParser()
			p.Marker = "abc123"
			sample := "@@NLR begin\n@proc\n13 10 34816 16 0 0 1 bash\n16 13 34816 16 0 0 1 " + mux +
				"\n@env\n/proc/13/environ\n@cwd\n/home/outer\n@@NLR end\n"
			for _, line := range strings.Split(sample, "\n") {
				if got, ok := p.Feed(line); ok && got.Cwd != "" {
					t.Fatalf("using outer shell directory %q while %s is foreground", got.Cwd, mux)
				}
			}
			if got := p.TickLine(); got != "abc123 16 13\n" {
				t.Fatalf("tick: %q", got)
			}
		})
	}
}
