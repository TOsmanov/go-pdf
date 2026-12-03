package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/TOsmanov/go-pdf/core"
	"github.com/TOsmanov/go-pdf/internal/config"
	response "github.com/TOsmanov/go-pdf/internal/lib/api"
	"github.com/TOsmanov/go-pdf/internal/lib/utils"
)

const exampleHTML = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>go-pdf example</title></head>
<body><h1>go-pdf</h1><p>This PDF was generated from the built-in example page.</p></body>
</html>`

func PDFHandler(log *slog.Logger,
	cfg *config.Config,
	sem *utils.Semaphore,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		const op = "handlers.PDFHandler"
		log.Debug(op)
		var params core.Params
		var data [][]byte
		var final []byte

		b, err := io.ReadAll(r.Body)
		if err != nil {
			response.ReturnError(log, w, r, http.StatusBadRequest, "failed to read request", op, err)
			return
		}
		defer r.Body.Close()

		if err = json.Unmarshal(b, &params); err != nil {
			response.ReturnError(log, w, r, http.StatusBadRequest, "failed to unmarshal request body", op, err)
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), cfg.ChromeTimeout)
		defer cancel()
		if err = params.Validation(ctx, log, cfg, "pdf"); err != nil {
			response.ReturnError(
				log, w, r, http.StatusBadRequest, fmt.Sprintf("failed validation: %v", err), op, err)
			return
		}

		log.Info("the request passed parameters", slog.Any("parameters", params))
		browser, err := config.NewBrowser(ctx)
		if err != nil {
			response.ReturnError(log, w, r, http.StatusInternalServerError, "failed to start browser", op, err)
			return
		}
		defer func() {
			if err := browser.Close(); err != nil {
				log.Debug("browser close finished with an error", slog.Any("error", err))
			}
		}()

		data, msg, err := MakeFinalPDF(ctx, log, cfg, browser.Context(), &params, sem)
		if err != nil {
			response.ReturnError(log, w, r, http.StatusInternalServerError, msg, op, err)
			return
		}

		log.Debug("prepare data is done", slog.Int("data count", len(data)))
		if err = core.MergeHTMLtoPDF(ctx, browser.Context(), data, &final, &params, cfg, log, sem); err != nil {
			response.ReturnError(log, w, r, http.StatusInternalServerError, "failed to merge HTML to PDF", op, err)
			return
		}

		log.Debug("merge is done", slog.String("file size", fmt.Sprintf("%.2fMb", float64(len(final))/(1<<20))))
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="result.pdf"`)
		if _, err := w.Write(final); err != nil {
			log.Debug("client disconnected while receiving PDF", slog.Any("error", err))
		}
	}
}

func DOCXHandler(log *slog.Logger,
	cfg *config.Config,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		const op = "handlers.DOCXHandler"
		log.Debug(op)
		var res []byte
		var params core.Params

		b, err := io.ReadAll(r.Body)
		if err != nil {
			response.ReturnError(log, w, r, http.StatusBadRequest, "failed to read request", op, err)
			return
		}
		defer r.Body.Close()

		if err = json.Unmarshal(b, &params); err != nil {
			response.ReturnError(log, w, r, http.StatusBadRequest, "failed to unmarshal request body", op, err)
			return
		}

		if err = params.Validation(r.Context(), log, cfg, "docx"); err != nil {
			response.ReturnError(
				log, w, r, http.StatusBadRequest, fmt.Sprintf("failed validation: %v", err), op, err)
			return
		}

		if len(params.Selector) == 0 {
			params.Selector = cfg.DocxSelector
		}

		if err := core.DOCXGrabber(params, &res, cfg.DocxSelector); err != nil {
			response.ReturnError(log, w, r, http.StatusInternalServerError, "failed to create DOCX", op, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
		if _, err := w.Write(res); err != nil {
			log.Debug("client disconnected while receiving DOCX", slog.Any("error", err))
		}
	}
}

func FaceHandler(log *slog.Logger, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		const op = "handlers.FaceHandler"
		log.Debug(op)
		if err := cfg.FaceTemplate.Execute(w, cfg.Face.Prefix); err != nil {
			response.ReturnError(log, w, r, http.StatusInternalServerError, "failed to execute template", op, err)
			return
		}
		log.Debug("the page has been sent successfully")
	}
}

func HealthHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"status":"ok"}`)
}

func ExampleHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, exampleHTML)
}
