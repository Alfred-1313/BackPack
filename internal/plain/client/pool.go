package client

import (
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/backpack/backpack/internal/plain/core"
	"github.com/sirupsen/logrus"
)

// maintainPool is the pool maintainer every plain client transport shares: fill the pool, then every ten seconds compare
// how many connections the server asked for with how many sat idle, grow by
// one when it asked for more, and shrink by one (by skipping the next
// request's dial) when it asked for far fewer.
// Do not let a burst or unreachable peer create unbounded handshake workers.
const plainPoolGrowth = 4

func plainPoolLimit(size int, mux bool, receiveBuffer int) int {
	limit := max(size*plainPoolGrowth, 1)
	if mux && receiveBuffer > 0 {
		return min(limit, max(size, (128*1024*1024)/receiveBuffer))
	}
	if mux {
		return limit
	}
	return max(limit, 64)
}

func (g *clientGen) beginPoolDial(limit int) (func(), bool) {
	g.dialMu.Lock()
	defer g.dialMu.Unlock()
	if g.ctx.Err() != nil || int(atomic.LoadInt32(&g.poolConnections)+atomic.LoadInt32(&g.dialingConnections)) >= max(limit, 1) {
		return nil, false
	}
	atomic.AddInt32(&g.dialingConnections, 1)
	var once sync.Once
	return func() { once.Do(func() { atomic.AddInt32(&g.dialingConnections, -1) }) }, true
}

func maintainPool(g *clientGen, poolSize int, ceiling int, aggressive bool, logger *logrus.Logger, dial func()) {
	for i := 0; i < poolSize; i++ { //initial pool filling
		go dial()
	}

	a := 4
	b := 5
	x := 3
	y := 4.0

	if aggressive {
		logger.Info("aggressive pool management enabled")
		a = 1
		b = 2
		x = 0
		y = 0.75
	}

	tickerPool := time.NewTicker(time.Second * 1)
	defer tickerPool.Stop()

	tickerLoad := time.NewTicker(time.Second * 10)
	defer tickerLoad.Stop()

	newPoolSize := poolSize // intial value
	var poolConnectionsSum int32 = 0

	for {
		select {
		case <-g.ctx.Done():
			return

		case <-tickerPool.C:
			atomic.AddInt32(&poolConnectionsSum, atomic.LoadInt32(&g.poolConnections))
			missing := newPoolSize - int(atomic.LoadInt32(&g.poolConnections)+atomic.LoadInt32(&g.dialingConnections))
			for i := 0; i < missing && g.ctx.Err() == nil; i++ {
				go dial()
			}

		case <-tickerLoad.C:
			loadConnections := (int(atomic.SwapInt32(&g.loadConnections, 0)) + 9) / 10

			poolConnectionsAvg := (int(atomic.LoadInt32(&poolConnectionsSum)) + 9) / 10 // +9 for ceil-like logic
			atomic.StoreInt32(&poolConnectionsSum, 0)                                   // Reset

			if (loadConnections+a) > poolConnectionsAvg*b && newPoolSize < ceiling {
				logger.Debugf("increasing pool size: %d -> %d, avg pool conn: %d, avg load conn: %d", newPoolSize, newPoolSize+1, poolConnectionsAvg, loadConnections)
				newPoolSize++

				go dial()
			} else if float64(loadConnections+x) < float64(poolConnectionsAvg)*y && newPoolSize > poolSize {
				logger.Debugf("decreasing pool size: %d -> %d, avg pool conn: %d, avg load conn: %d", newPoolSize, newPoolSize-1, poolConnectionsAvg, loadConnections)
				newPoolSize--

				select {
				case g.controlFlow <- struct{}{}:
				default:
				}
			}
		}
	}
}

// netControl is a generation's control connection, set by the dialer and read
// by the handler and by Restart.
type netControl struct{ p atomic.Pointer[net.Conn] }

func (c *netControl) Set(conn net.Conn) { c.p.Store(&conn) }

func (c *netControl) Get() net.Conn {
	if p := c.p.Load(); p != nil {
		return *p
	}
	return nil
}

// wsControl is the same for a websocket control channel.
type wsControl struct {
	p atomic.Pointer[core.WSConn]
}

func (c *wsControl) Set(conn *core.WSConn) { c.p.Store(conn) }
func (c *wsControl) Get() *core.WSConn     { return c.p.Load() }
