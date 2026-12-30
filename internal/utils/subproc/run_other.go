//go:build !linux

package subproc

import (
	"context"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// Process supervises a child command on non-Linux platforms.
type Process struct {
	cmd      *exec.Cmd
	pid      int
	done     chan struct{}
	waitErr  error
	stopOnce sync.Once
	killMu   sync.Mutex
	exited   bool
}

// Start launches cmd.
func Start(cmd *exec.Cmd) (*Process, error) {
	return StartWithPdeathsig(cmd, 0)
}

// StartWithPdeathsig launches cmd; sig is unused on non-Linux platforms.
func StartWithPdeathsig(cmd *exec.Cmd, _ syscall.Signal) (*Process, error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &Process{cmd: cmd, pid: cmd.Process.Pid, done: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		p.killMu.Lock()
		p.exited = true
		p.waitErr = err
		p.killMu.Unlock()
		close(p.done)
	}()
	return p, nil
}

// PID returns the child process ID.
func (p *Process) PID() int {
	if p == nil {
		return 0
	}
	return p.pid
}

// Done is closed after the child exits.
func (p *Process) Done() <-chan struct{} {
	return p.done
}

// Wait blocks until the child finishes and returns its wait error.
func (p *Process) Wait() error {
	<-p.done
	return p.waitErr
}

func (p *Process) signal(sig os.Signal) {
	p.killMu.Lock()
	defer p.killMu.Unlock()
	if !p.exited && p.cmd.Process != nil {
		_ = p.cmd.Process.Signal(sig)
	}
}

// Stop sends an interrupt signal, waits up to grace, and then kills the child.
func (p *Process) Stop(grace time.Duration) error {
	if p == nil {
		return nil
	}
	if grace <= 0 {
		grace = 4 * time.Second
	}
	p.stopOnce.Do(func() {
		p.signal(os.Interrupt)
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case <-p.done:
		case <-timer.C:
			p.signal(os.Kill)
			<-p.done
		}
	})
	<-p.done
	return p.waitErr
}

// Kill immediately kills the child and waits for exit.
func (p *Process) Kill() error {
	if p == nil {
		return nil
	}
	p.signal(os.Kill)
	<-p.done
	return p.waitErr
}

// Run starts cmd and stops it when ctx is canceled.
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
