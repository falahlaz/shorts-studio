package mcpserver

import (
	"net/url"
	"testing"
)

func TestFetcherHosts(t *testing.T) {
	f := newFetcher(nil, false)
	for raw, ok := range map[string]bool{
		"https://files.oaiusercontent.com/file-abc?sig=1": true,
		"https://sdmntprwestus.oaiusercontent.com/x":      true,
		"https://chatgpt.com/backend-api/files/x":         true,
		"http://files.oaiusercontent.com/x":               false,
		"https://oaiusercontent.com.evil.com/x":           false,
		"https://127.0.0.1/x":                             false,
		"https://169.254.169.254/latest":                  false,
	} {
		u, _ := url.Parse(raw)
		if err := f.check(u); (err == nil) != ok {
			t.Errorf("%s: err=%v want ok=%v", raw, err, ok)
		}
	}
}
