// Package computestatus exposes only the coordinator's aggregate reader surface.
package computestatus

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const Unavailable = "Compute status unavailable. Try again later."

type Client struct {
	origin, token string
	http          *http.Client
	now           func() time.Time
}

func New(origin, tokenFile, caFile string) (*Client, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, fmt.Errorf("compute URL must be an HTTPS origin")
	}
	file, err := os.Open(tokenFile)
	if err != nil {
		return nil, fmt.Errorf("cannot read compute reader token file")
	}
	data, err := io.ReadAll(io.LimitReader(file, 130))
	file.Close()
	if err != nil {
		return nil, fmt.Errorf("cannot read compute reader token file")
	}
	token := strings.TrimSpace(string(data))
	if len(token) < 26 || len(token) > 128 || strings.ContainsAny(token, " \r\n\t") {
		return nil, fmt.Errorf("invalid compute reader token file")
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile != "" {
		data, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("cannot read compute CA file")
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(data) {
			return nil, fmt.Errorf("invalid compute CA file")
		}
		config.RootCAs = roots
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.TLSClientConfig = config
	transport.MaxConnsPerHost = 2
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Client{origin: strings.TrimSuffix(origin, "/"), token: token, http: client, now: time.Now}, nil
}

func (c *Client) Status(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.origin+"/v1/metrics", nil)
	if err != nil {
		return Unavailable
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	response, err := c.http.Do(request)
	if err != nil {
		return Unavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Unavailable
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 4097))
	if err != nil || len(data) > 4096 {
		return Unavailable
	}
	var metrics struct {
		Workers  *int       `json:"workers_available"`
		Jobs     *int       `json:"jobs_active"`
		Queued   *int       `json:"tiles_queued"`
		Running  *int       `json:"tiles_running"`
		Observed *time.Time `json:"observed_at"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&metrics) != nil {
		return Unavailable
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return Unavailable
	}
	for _, count := range []*int{metrics.Workers, metrics.Jobs, metrics.Queued, metrics.Running} {
		if count == nil || *count < 0 {
			return Unavailable
		}
	}
	if metrics.Observed == nil || metrics.Observed.IsZero() {
		return Unavailable
	}
	age := c.now().Sub(*metrics.Observed)
	if age > 30*time.Second || age < -5*time.Second {
		return Unavailable
	}
	return fmt.Sprintf("Compute: %d available workers; %d active jobs; %d queued tiles; %d running tiles. Observed %s.", *metrics.Workers, *metrics.Jobs, *metrics.Queued, *metrics.Running, metrics.Observed.UTC().Format(time.RFC3339))
}
