package core

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/TOsmanov/go-pdf/internal/config"
	"github.com/stretchr/testify/assert"
)

func validationFixture(t *testing.T) (*slog.Logger, *config.Config, string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cfg := &config.Config{}
	cfg.PdfTitleSelector = "h1"
	cfg.UrlsLimit = 30
	cfg.TrustedHosts = []string{strings.TrimPrefix(server.URL, "http://")}
	return log, cfg, server.URL
}

func TestValidationPdf(t *testing.T) {
	log, cfg, validURL := validationFixture(t)
	params := Params{
		Urls:     []string{"not-valid url", validURL, "", "tewfger"},
		Selector: Selector,
	}
	err := params.Validation(context.Background(), log, cfg, "pdf")
	assert.Nil(t, err)
	assert.Equal(t, Params{
		Urls: []string{validURL}, Selector: Selector, TitleSelector: "h1",
	}, params)
}

func TestValidationHost(t *testing.T) {
	log, cfg, validURL := validationFixture(t)
	params := Params{
		Urls:     []string{"not-valid url", validURL, "http://127.0.0.2/badurl", ""},
		Selector: Selector,
	}
	err := params.Validation(context.Background(), log, cfg, "pdf")
	assert.Nil(t, err)
	assert.Equal(t, []string{validURL}, params.Urls)
}

func TestValidationProtocol(t *testing.T) {
	parsed, err := url.Parse("http://example.com/page")
	assert.Nil(t, err)
	valid, msg, original := validationURL(parsed, nil, true)
	assert.Equal(t, "https://example.com/page", valid)
	assert.NotEmpty(t, msg)
	assert.Equal(t, valid, original)
}

func TestValidationDocx(t *testing.T) {
	log, cfg, validURL := validationFixture(t)
	params := Params{
		Urls:     []string{"not-valid url", validURL, "", "tewfger"},
		Selector: Selector,
	}
	err := params.Validation(context.Background(), log, cfg, "docx")
	assert.Nil(t, err)
	assert.Equal(t, Params{
		Urls: []string{validURL}, Selector: Selector, TitleSelector: "h1",
	}, params)
}
