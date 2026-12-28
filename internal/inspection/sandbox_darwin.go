//go:build darwin && arm64 && cgo

package inspection

/*
#include <libproc.h>
#include <sys/resource.h>
static int overBudget(long pid) {
 struct proc_taskinfo info;
 int count=proc_pidinfo(pid,PROC_PIDTASKINFO,0,&info,sizeof(info));
 if(count!=sizeof(info))return -1;
 return info.pti_resident_size > (512ULL<<20);
}
*/
import "C"

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// One process at a time. No forks, network, mailbox directories, arbitrary
// writes, user configuration, PATH search, temporary files or inherited env.
const profile = `(version 1)
(deny default)
(allow process-exec (literal %q))
(allow file-read* (literal %q) (literal "/") (literal "/dev/null") (literal "/dev/urandom") (literal "/dev/random")
 (subpath "/System") (subpath "/usr/lib") (subpath "/opt/homebrew/Cellar")
 (subpath "/opt/homebrew/opt") (subpath "/opt/homebrew/lib")
 (subpath "/opt/homebrew/share/tessdata") (subpath "/opt/homebrew/etc/fonts")
 (subpath "/opt/homebrew/share/poppler") (subpath "/Library/Fonts") (subpath "/opt/homebrew/var/cache/fontconfig"))
(allow sysctl-read)`

const supportedWorker = true

func run(ctx context.Context, tool string, args []string, input []byte, max int) ([]byte, error) {
	var path string
	var err error
	switch tool {
	case "worker":
		path, err = os.Executable()
	case "pdftotext", "pdftoppm", "pdfinfo", "tesseract":
		path = "/opt/homebrew/bin/" + tool
	default:
		return nil, errUnavailable
	}
	if err != nil {
		return nil, errUnavailable
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil || tool != "worker" && !strings.HasPrefix(path, "/opt/homebrew/Cellar/") {
		return nil, errUnavailable
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", append([]string{"-p", fmt.Sprintf(profile, path, path), path}, args...)...)
	cmd.Dir = "/"
	cmd.Env = []string{"LANG=C", "OMP_THREAD_LIMIT=1", "GOMAXPROCS=1", "GOMEMLIMIT=300MiB", "HOME=/nonexistent", "TESSDATA_PREFIX=/opt/homebrew/share/tessdata"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdin = bytes.NewReader(input)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, errUnavailable
	}
	var diagnostic bytes.Buffer
	cmd.Stderr = limitedDiagnostic{&diagnostic}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	if err = cmd.Start(); err != nil {
		return nil, errUnavailable
	}
	done := make(chan struct{})
	stopped := make(chan bool, 1)
	go func() {
		timer := time.NewTicker(5 * time.Millisecond)
		defer timer.Stop()
		for {
			select {
			case <-done:
				stopped <- false
				return
			case <-timer.C:
				// A process can exit between the tick and proc_pidinfo. The
				// final kernel high-water mark is mandatory even if no sample ran.
				measured := C.overBudget(C.long(cmd.Process.Pid))
				if measured == 1 {
					cmd.Cancel()
					stopped <- true
					return
				}
			}
		}
	}()
	out, err := io.ReadAll(io.LimitReader(stdout, int64(max)+1))
	if err != nil || len(out) > max {
		cmd.Cancel()
	}
	close(done)
	exceeded := <-stopped
	waitErr := cmd.Wait()
	if exceeded || err != nil || len(out) > max || ctx.Err() != nil || cmd.ProcessState == nil {
		return nil, errIncomplete
	}
	usage, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage)
	if !ok || usage == nil || !validPeak(usage.Maxrss) {
		return nil, errIncomplete
	}
	if peak, ok := ctx.Value(peakKey{}).(*int64); ok && usage.Maxrss > *peak {
		*peak = usage.Maxrss
	}
	if waitErr != nil {
		if cmd.ProcessState.ExitCode() == 42 {
			return nil, errUnsupported
		}
		return nil, errIncomplete
	}
	if diagnostic.Len() != 0 && (tool == "pdftotext" || tool == "pdfinfo" || tool == "pdftoppm") {
		return nil, errIncomplete
	}
	return out, nil
}

type limitedDiagnostic struct{ b *bytes.Buffer }

func (l limitedDiagnostic) Write(p []byte) (int, error) {
	if l.b.Len() == 0 && len(p) > 0 {
		l.b.WriteByte(1)
	}
	return len(p), nil
}
