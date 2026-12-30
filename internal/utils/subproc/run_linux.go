//go:build linux

package subproc

import (
	"context"
	"os/exec"
	"runtime"
	"sync"
	"syscall"
	"time"
)

// Process supervises a child command placed in its own process group and bound
// to its spawning OS thread with Pdeathsig, so abrupt parent death cannot leave
// the child or its grandchildren orphaned.
type Process struct {
	pid      int
	done     chan struct{}
	waitErr  error
	stopOnce sync.Once
	killMu   sync.Mutex
	exited   bool
}

// Start launches cmd in its own process group with Pdeathsig=SIGKILL.
func Start(cmd *exec.Cmd) (*Process, error) {
	return StartWithPdeathsig(cmd, syscall.SIGKILL)
}

// StartWithPdeathsig launches cmd in its own process group and asks the Linux
// kernel to send sig if the spawning OS thread exits before the child is reaped.
// Because Linux binds Pdeathsig to the calling thread rather than the process,
// the goroutine that starts cmd stays locked to its OS thread until cmd.Wait
// returns.
func StartWithPdeathsig(cmd *exec.Cmd, sig syscall.Signal) (*Process, error) {
	var attr syscall.SysProcAttr
	if cmd.SysProcAttr != nil {
		attr = *cmd.SysProcAttr
	}
	attr.Setpgid = true
	attr.Pdeathsig = sig
	cmd.SysProcAttr = &attr
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = 2 * time.Second
	}

	p := &Process{done: make(chan struct{})}
	started := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := cmd.Start(); err != nil {
			started <- err
			return
		}
		pid := cmd.Process.Pid
		p.pid = pid
		started <- nil
		err := cmd.Wait()
		p.killMu.Lock()
		p.exited = true
		p.waitErr = err
		p.killMu.Unlock()
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		close(p.done)
	}()
	if err := <-started; err != nil {
		return nil, err
	}
	return p, nil
}

// PID returns the leader process ID of the started process group.
func (p *Process) PID() int {
	if p == nil {
		return 0
	}
	return p.pid
}

// Done is closed after the child exits, its process group is reaped, and Wait
// results are visible.
func (p *Process) Done() <-chan struct{} {
	return p.done
}

// Wait blocks until the child finishes and returns its wait error.
func (p *Process) Wait() error {
	<-p.done
	return p.waitErr
}

func (p *Process) signalGroup(sig syscall.Signal) {
	p.killMu.Lock()
	defer p.killMu.Unlock()
	if !p.exited && p.pid > 0 {
		_ = syscall.Kill(-p.pid, sig)
	}
}

// Stop sends SIGTERM to the entire process group, waits up to grace, and
// escalates to SIGKILL if the process has not exited.
func (p *Process) Stop(grace time.Duration) error {
	if p == nil {
		return nil
	}
	if grace <= 0 {
		grace = 4 * time.Second
	}
	p.stopOnce.Do(func() {
		p.signalGroup(syscall.SIGTERM)
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case <-p.done:
		case <-timer.C:
			p.signalGroup(syscall.SIGKILL)
			<-p.done
		}
	})
	<-p.done
	return p.waitErr
}

// Kill immediately sends SIGKILL to the entire process group and waits for exit.
func (p *Process) Kill() error {
	if p == nil {
		return nil
	}
	p.signalGroup(syscall.SIGKILL)
	<-p.done
	return p.waitErr
}

// Run starts cmd under Start and stops the process group when ctx is canceled.
func Run(ctx context.Context, cmd *exec.Cmd, grace time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p, err := Start(cmd)
	if err != nil {
		return err
	}
	select {
	case <-p.Done():
		return p.Wait()
	case <-ctx.Done():
		return p.Stop(grace)
	}
}
