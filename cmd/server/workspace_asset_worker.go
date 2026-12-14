package main

import (
	"context"
	"time"

	"go.uber.org/zap"
)

func startWorkspaceAssetWorker(ctx context.Context, process func(context.Context) error, logger *zap.Logger) *periodicWorker {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	worker := &periodicWorker{cancel: cancel, done: done, started: true}
	go func() {
		defer worker.markStopped()
		defer close(done)
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			runCtx, stop := context.WithTimeout(ctx, time.Minute)
			err := process(runCtx)
			stop()
			if err != nil && ctx.Err() == nil {
				logger.Warn("workspace asset maintenance failed", zap.Error(err))
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return worker
}
