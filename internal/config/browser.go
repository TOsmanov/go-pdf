package config

import (
	"context"
	"sync"
	"time"

	"github.com/chromedp/chromedp"
)

const browserCloseTimeout = 5 * time.Second

type Browser struct {
	ctx         context.Context
	allocCancel context.CancelFunc
	closeOnce   sync.Once
	closeErr    error
}

func NewBrowser(ctx context.Context) (*Browser, error) {
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("disable-gpu", true),
	)
	allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, opts...)
	browserCtx, browserCancel := chromedp.NewContext(allocCtx)
	if err := chromedp.Run(browserCtx); err != nil {
		browserCancel()
		allocCancel()
		return nil, err
	}

	return &Browser{
		ctx:         browserCtx,
		allocCancel: allocCancel,
	}, nil
}

func (b *Browser) Context() context.Context {
	return b.ctx
}

func (b *Browser) Close() error {
	b.closeOnce.Do(func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(b.ctx), browserCloseTimeout)
		defer cancel()
		b.closeErr = chromedp.Cancel(closeCtx)
		b.allocCancel()
	})
	return b.closeErr
}
