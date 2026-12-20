package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// fileRef is what ChatGPT passes for a tool parameter listed in
// _meta["openai/fileParams"]: a short-lived link to a file from the chat.
type fileRef struct {
	DownloadURL string `json:"download_url" jsonschema:"temporary download URL of the file, provided by ChatGPT"`
	FileID      string `json:"file_id" jsonschema:"ChatGPT file id"`
	MimeType    string `json:"mime_type,omitempty" jsonschema:"MIME type, if known"`
	FileName    string `json:"file_name,omitempty" jsonschema:"original file name, if known"`
}

const maxFetch = 50 << 20

// defaultFileHosts are the domains ChatGPT serves conversation files from.
// Downloads anywhere else are refused so the tool cannot be used to make the
// server fetch arbitrary URLs.
var defaultFileHosts = []string{"oaiusercontent.com", "openai.com", "chatgpt.com", "oaistatic.com"}

// ChatGPT also hands out signed links to OpenAI's Azure blob accounts, e.g.
// oaisdmntprindiasocentral.blob.core.windows.net. Only oai* accounts pass.
var openAIBlobRe = regexp.MustCompile(`^oai[a-z0-9]{0,60}\.blob\.core\.windows\.net$`)

type fetcher struct {
	hosts     []string
	allowHTTP bool // tests only
	client    *http.Client
}

func newFetcher(hosts []string, allowHTTP bool) *fetcher {
	if len(hosts) == 0 {
		hosts = defaultFileHosts
	}
	f := &fetcher{hosts: hosts, allowHTTP: allowHTTP}
	f.client = &http.Client{
		Timeout: 2 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return f.check(req.URL)
		},
	}
	return f
}

func (f *fetcher) check(u *url.URL) error {
	if u.Scheme != "https" && !(f.allowHTTP && u.Scheme == "http") {
		return fmt.Errorf("download URL must be https (got %q)", u.Scheme)
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) != nil && !f.allowHTTP {
		return fmt.Errorf("download host %s is not allowed", host)
	}
	for _, h := range f.hosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return nil
		}
	}
	if openAIBlobRe.MatchString(host) {
		return nil
	}
	return fmt.Errorf("download host %s is not a ChatGPT file host", host)
}

func (f *fetcher) get(ctx context.Context, raw string) ([]byte, string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, "", fmt.Errorf("invalid download_url: %w", err)
	}
	if err := f.check(u); err != nil {
		return nil, "", err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	res, err := f.client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("download failed: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("download failed: HTTP %d from %s", res.StatusCode, u.Hostname())
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxFetch+1))
	if err != nil {
		return nil, "", fmt.Errorf("download failed: %w", err)
	}
	if len(b) > maxFetch {
		return nil, "", errors.New("file larger than 50 MB")
	}
	return b, res.Header.Get("Content-Type"), nil
}
