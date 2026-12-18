package service

import (
	"context"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

func (s *AccountTestService) runAutoAudio(parent context.Context) {
	repo, err := s.AudioRepository()
	if err != nil || s.openaiGatewayService == nil {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 58*time.Second)
	defer cancel()
	scan, err := repo.ClaimAudioScan(ctx)
	if err != nil {
		logger.LegacyPrintf("service.audio", "scan failed: %v", err)
		return
	}
	// Include long-running requests whose usage is not recorded yet.
	if c := s.openaiGatewayService.concurrencyService; c != nil && len(scan.Candidates) > 0 {
		active, err := c.GetAccountConcurrencyBatch(ctx, scan.Candidates)
		if err != nil {
			logger.LegacyPrintf("service.audio", "could not read concurrency: %v", err)
		}
		for _, id := range scan.Candidates {
			if active[id] > 0 {
				scan.IDs = append(scan.IDs, id)
			}
		}
	}
	if len(scan.IDs) == 0 {
		return
	}
	queue := make(chan int64, len(scan.IDs))
	for _, id := range scan.IDs {
		queue <- id
	}
	close(queue)
	var wg sync.WaitGroup
	for range min(6, len(scan.IDs)) {
		wg.Go(func() {
			defer func() {
				if recover() != nil {
					logger.LegacyPrintf("service.audio", "audio worker stopped unexpectedly")
				}
			}()
			for id := range queue {
				if ctx.Err() != nil {
					return
				}
				if _, err := s.CheckAudio(ctx, id, &scan); err != nil && ctx.Err() == nil {
					logger.LegacyPrintf("service.audio", "account %d check skipped: %v", id, err)
				}
			}
		})
	}
	wg.Wait()
}
