package sched

import (
	"context"
	"sync"
	"time"

	"aztecmonitor/aztec"
	"aztecmonitor/base"
	"aztecmonitor/conf"

	"github.com/golang/glog"
)

type Controller struct {
	ctx    context.Context
	cancel context.CancelFunc

	checkers []base.CheckerTrait
	conf     *conf.NodeConfig

	// WaitGroup for managing goroutine lifecycle
	wg sync.WaitGroup

	// Flag to indicate if controller is stopped
	stopped bool
	mu      sync.RWMutex
}

func NewController(parent context.Context, conf *conf.NodeConfig) *Controller {
	ctx, cancel := context.WithCancel(parent)
	c := &Controller{
		ctx:    ctx,
		cancel: cancel,
		conf:   conf,
	}

	// Create Aztec checkers
	for i, aztecConf := range c.conf.Aztec {
		if aztecConf == nil {
			glog.Errorf("Aztec config[%d] is nil, skipping", i)
			continue
		}
		glog.Infof("Creating Aztec checker for %s", aztecConf.HostName)
		checker := aztec.NewAztecCheckerImpl(c.ctx, aztecConf)
		c.checkers = append(c.checkers, checker)
	}

	glog.Infof("Created %d checkers total", len(c.checkers))
	return c
}

func (c *Controller) startChecker(checker base.CheckerTrait) {
	defer c.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			glog.Errorf("Checker %s (%s) panic recovered: %v",
				checker.GetHostName(), checker.GetChainName(), r)
		}
	}()

	glog.Infof("[Controller] Starting checker: %s (%s)",
		checker.GetHostName(), checker.GetChainName())

	// Start the checker
	checker.Start()

	glog.Infof("[Controller] Checker stopped: %s (%s)",
		checker.GetHostName(), checker.GetChainName())
}

func (c *Controller) IsStopped() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.stopped
}

func (c *Controller) Start() {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		glog.Warning("Controller is already stopped, cannot start")
		return
	}
	c.mu.Unlock()

	glog.Infof("Starting controller with %d checkers", len(c.checkers))

	// Start all checkers
	for _, checker := range c.checkers {
		if checker != nil {
			c.wg.Add(1)
			go c.startChecker(checker)
		}
	}

	glog.Info("All checkers started")
}

func (c *Controller) Stop() {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		glog.Info("Controller is already stopped")
		return
	}
	c.stopped = true
	c.mu.Unlock()

	glog.Info("Stopping controller...")

	// Cancel context to notify all checkers to stop
	c.cancel()

	// Wait for all goroutines to complete with timeout
	done := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		glog.Info("All checkers stopped successfully")
	case <-time.After(30 * time.Second):
		glog.Warning("Timeout waiting for checkers to stop")
	}
}

// GetStats returns statistics about the controller
func (c *Controller) GetStats() map[string]interface{} {
	stats := map[string]interface{}{
		"total_checkers": len(c.checkers),
		"stopped":        c.IsStopped(),
		"aztec_checkers": len(c.conf.Aztec),
	}

	return stats
}
