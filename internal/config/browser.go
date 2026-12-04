package config

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/chromedp/chromedp"
)

const (
	browserCloseTimeout = 5 * time.Second
	profileCleanupDelay = 100 * time.Millisecond
)

type Browser struct {
	ctx         context.Context
	allocCancel context.CancelFunc
	userDataDir string
	closeOnce   sync.Once
	closeErr    error
}

func NewBrowser(ctx context.Context) (*Browser, error) {
	userDataDir, err := os.MkdirTemp("", "gopdf-chrome-")
	if err != nil {
		return nil, err
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.UserDataDir(userDataDir),
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("disable-gpu", true),
	)
	allocCtx, allocCancel := chromedp.NewExecAllocator(context.Background(), opts...)
	browserCtx, browserCancel := chromedp.NewContext(allocCtx)
	stopStartupCancel := context.AfterFunc(ctx, browserCancel)
	err = chromedp.Run(browserCtx)
	stopStartupCancel()
	if err != nil {
		browserCancel()
		allocCancel()
		return nil, errors.Join(err, removeProfileAfterCrash(userDataDir))
	}

	return &Browser{
		ctx:         browserCtx,
		allocCancel: allocCancel,
		userDataDir: userDataDir,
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
		if b.closeErr != nil {
			b.closeErr = errors.Join(b.closeErr, removeProfileAfterCrash(b.userDataDir))
		} else if err := os.RemoveAll(b.userDataDir); err != nil {
			b.closeErr = err
		}
	})
	return b.closeErr
}

func removeProfileAfterCrash(userDataDir string) error {
	time.Sleep(profileCleanupDelay)
	return os.RemoveAll(userDataDir)
}
