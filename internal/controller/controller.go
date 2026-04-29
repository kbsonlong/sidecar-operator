package controller

import (
	"context"
	"log/slog"
	"time"
)

type Controller struct {
	logger            *slog.Logger
	reconcileInterval time.Duration
}

func New(logger *slog.Logger, reconcileInterval time.Duration) *Controller {
	return &Controller{
		logger:            logger,
		reconcileInterval: reconcileInterval,
	}
}

func (c *Controller) Run(ctx context.Context) {
	ticker := time.NewTicker(c.reconcileInterval)
	defer ticker.Stop()

	c.logger.Info("controller loop started")

	for {
		if err := c.reconcile(ctx); err != nil {
			c.logger.Error("reconcile failed", "err", err)
		}

		select {
		case <-ctx.Done():
			c.logger.Info("controller loop stopped")
			return
		case <-ticker.C:
		}
	}
}

func (c *Controller) reconcile(context.Context) error {
	c.logger.Debug("reconcile tick")
	return nil
}
