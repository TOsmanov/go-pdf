package handlers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"

	"github.com/TOsmanov/go-pdf/core"
	"github.com/TOsmanov/go-pdf/internal/config"
	"github.com/TOsmanov/go-pdf/internal/lib/utils"
	"github.com/chromedp/chromedp"
)

type pageResult struct {
	index     int
	html      []byte
	toc       core.Page
	landscape bool
	msg       string
	err       error
}

func prepareToCData(pages map[int]core.Page, count int) []core.Page {
	var arr []core.Page
	for i := 0; i < count; i++ {
		if len(pages[i].Title) > 0 {
			arr = append(arr, pages[i])
		}
	}
	return arr
}

func MakeFinalPDF(
	ctx context.Context,
	log *slog.Logger,
	cfg *config.Config,
	browserCtx context.Context,
	params *core.Params,
	sem *utils.Semaphore,
) ([][]byte, string, error) {
	size := len(params.Urls)
	results := make(chan pageResult, size)
	var wg sync.WaitGroup

	for i, pageURL := range params.Urls {
		wg.Add(1)
		go func(i int, pageURL string) {
			defer wg.Done()
			if err := sem.Acquire(ctx); err != nil {
				results <- pageResult{index: i, msg: "failed to acquire browser slot", err: err}
				return
			}
			defer sem.Release()

			pageParams := *params
			tabCtx, tabCancel := chromedp.NewContext(browserCtx, chromedp.WithNewBrowserContext())
			stopRequestCancel := context.AfterFunc(ctx, tabCancel)
			defer func() {
				stopRequestCancel()
				tabCancel()
			}()

			log.Debug("start chrome for grab", slog.Int("index", i), slog.Any("URL", pageURL))
			var res string
			var pageToC string
			if err := chromedp.Run(tabCtx, core.PageGrabber(
				i, pageURL, &pageParams, cfg.GrabScript, &res, &pageToC,
			)); err != nil {
				results <- pageResult{index: i, msg: "failed page grab", err: err}
				return
			}

			var page core.Page
			if len(pageToC) > 0 {
				if err := json.Unmarshal([]byte(pageToC), &page); err != nil {
					results <- pageResult{index: i, msg: "failed to unmarshal table of content", err: err}
					return
				}
			}
			results <- pageResult{
				index: i, html: []byte(res), toc: page, landscape: pageParams.FinalLandscape,
			}
			log.Debug("page grab is done", slog.Int("index", i), slog.String("URL", pageURL))
		}(i, pageURL)
	}

	wg.Wait()
	close(results)

	output := make(map[int][]byte, size)
	tocData := make(map[int]core.Page, size)
	for result := range results {
		if result.err != nil {
			return nil, result.msg, fmt.Errorf("url %d: %w", result.index, result.err)
		}
		output[result.index] = result.html
		tocData[result.index] = result.toc
		params.FinalLandscape = params.FinalLandscape || result.landscape
	}

	log.Debug("grab of all pages has been done successfully")
	data := prepareHTMLData(output, size)
	params.ToC = prepareToCData(tocData, size)

	if params.EnableToCPage {
		var tocPage string
		if err := core.ToCPageHTML(params, &tocPage, cfg); err != nil {
			return nil, "failed to prepare ToC pages", err
		}
		data = append([][]byte{[]byte(tocPage)}, data...)
	}

	if params.EnableTitlePage {
		var titlePage string
		if err := core.TitlePageHTML(params, &titlePage, cfg); err != nil {
			return nil, "failed to prepare title page", err
		}
		data = append([][]byte{[]byte(titlePage)}, data...)
	}

	return data, "", nil
}

func prepareHTMLData(pages map[int][]byte, count int) [][]byte {
	var arr [][]byte
	for i := 0; i < count; i++ {
		if len(pages[i]) > 0 {
			encoded := make([]byte, base64.StdEncoding.EncodedLen(len(pages[i])))
			base64.StdEncoding.Encode(encoded, pages[i])

			result := make([]byte, 0, len(encoded)+6)
			result = append(result, "GOB64{"...)
			result = append(result, encoded...)
			result = append(result, '}')

			arr = append(arr, result)
		}
	}
	return arr
}
