package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	requestTimeout = 30 * time.Second
	connectRetries = 3
)

type Kind string

const (
	KindFlow   Kind = "flow"
	KindFlash  Kind = "flash"
	KindSyouyu Kind = "syouyu"
)

type Config struct {
	Endpoint          string
	APIKey            string
	OrganizationID    string
	AllowInsecureHTTP bool
	OperationTimeout  time.Duration
	UserAgent         string
}

type Client struct {
	http             *http.Client
	endpoint         *url.URL
	apiKey           string
	organizationID   string
	operationTimeout time.Duration
	pollInterval     time.Duration
	userAgent        string
}

type Service struct {
	ID             string          `json:"id"`
	OrganizationID string          `json:"organization_id"`
	ProjectID      string          `json:"project_id"`
	Provider       string          `json:"provider"`
	Name           string          `json:"name"`
	Generation     int64           `json:"generation"`
	State          string          `json:"state"`
	Spec           json.RawMessage `json:"spec"`
	Status         json.RawMessage `json:"status"`
	CreatedAt      string          `json:"created_at"`
	UpdatedAt      string          `json:"updated_at"`
}

type CreateRequest struct {
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	Spec      any    `json:"spec"`
}

type UpdateRequest struct {
	Name string `json:"name"`
	Spec any    `json:"spec"`
}

type APIError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("HeteroCloud API returned HTTP %d (%s): %s", e.StatusCode, e.Code, e.Message)
}

type transportError struct {
	err error
}

func (e *transportError) Error() string {
	return fmt.Sprintf("send HeteroCloud API request: %s", e.err)
}

func (e *transportError) Unwrap() error {
	return e.err
}

func New(config Config) (*Client, error) {
	endpoint, err := url.Parse(config.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("parse endpoint: %w", err)
	}
	if endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return nil, errors.New("endpoint must be an absolute origin without credentials, query, or fragment")
	}
	if endpoint.Scheme != "https" && !(config.AllowInsecureHTTP && endpoint.Scheme == "http") {
		return nil, errors.New("endpoint must use HTTPS; set allow_insecure_http only for a private lab")
	}
	if !validAPIKey(config.APIKey) {
		return nil, errors.New("api_key must start with hc_ and contain no whitespace or control characters")
	}
	if strings.TrimSpace(config.OrganizationID) == "" {
		return nil, errors.New("organization_id is required")
	}
	if config.OperationTimeout <= 0 {
		return nil, errors.New("operation timeout must be positive")
	}
	endpoint.Path = "/"
	endpoint.RawPath = ""
	return &Client{
		http:             &http.Client{Timeout: requestTimeout},
		endpoint:         endpoint,
		apiKey:           config.APIKey,
		organizationID:   config.OrganizationID,
		operationTimeout: config.OperationTimeout,
		pollInterval:     2 * time.Second,
		userAgent:        config.UserAgent,
	}, nil
}

func validAPIKey(value string) bool {
	if !strings.HasPrefix(value, "hc_") || len(value) > 4096 {
		return false
	}
	return !strings.ContainsFunc(value, func(r rune) bool {
		return r <= ' ' || r == 0x7f
	})
}

func (c *Client) List(ctx context.Context, kind Kind, projectID string) ([]Service, error) {
	endpoint, err := c.collectionURL(kind)
	if err != nil {
		return nil, err
	}
	if projectID != "" {
		query := endpoint.Query()
		query.Set("project_id", projectID)
		endpoint.RawQuery = query.Encode()
	}
	var result struct {
		Items []Service `json:"items"`
	}
	if err := c.getWithRetry(ctx, endpoint, &result); err != nil {
		return nil, err
	}
	return result.Items, nil
}

func (c *Client) Get(ctx context.Context, kind Kind, id string) (*Service, error) {
	endpoint, err := c.serviceURL(kind, id)
	if err != nil {
		return nil, err
	}
	var service Service
	if err := c.getWithRetry(ctx, endpoint, &service); err != nil {
		return nil, err
	}
	if service.Provider != string(kind) {
		return nil, fmt.Errorf("service %s belongs to provider %s, not %s", id, service.Provider, kind)
	}
	return &service, nil
}

func (c *Client) Create(ctx context.Context, kind Kind, request CreateRequest) (*Service, error) {
	endpoint, err := c.collectionURL(kind)
	if err != nil {
		return nil, err
	}
	return c.mutate(ctx, http.MethodPost, endpoint, request, kind)
}

func (c *Client) Update(ctx context.Context, kind Kind, id string, request UpdateRequest) (*Service, error) {
	endpoint, err := c.serviceURL(kind, id)
	if err != nil {
		return nil, err
	}
	method := http.MethodPut
	if kind == KindFlow {
		method = http.MethodPatch
	}
	return c.mutate(ctx, method, endpoint, request, kind)
}

func (c *Client) Delete(ctx context.Context, kind Kind, id string) error {
	endpoint, err := c.serviceURL(kind, id)
	if err != nil {
		return err
	}
	_, err = c.mutate(ctx, http.MethodDelete, endpoint, nil, kind)
	return err
}

func (c *Client) WaitReady(ctx context.Context, kind Kind, id string) (*Service, error) {
	ctx, cancel := context.WithTimeout(ctx, c.operationTimeout)
	defer cancel()
	for {
		service, err := c.Get(ctx, kind, id)
		if err == nil {
			switch service.State {
			case "ready":
				return service, nil
			case "error":
				return nil, fmt.Errorf("service %s entered the error state: %s", id, compactJSON(service.Status))
			}
		} else if !IsTransient(err) {
			return nil, err
		}
		if err := sleepContext(ctx, c.pollInterval); err != nil {
			return nil, fmt.Errorf("service %s did not become ready within %s: %w", id, c.operationTimeout, err)
		}
	}
}

func (c *Client) WaitDeleted(ctx context.Context, kind Kind, id string) error {
	ctx, cancel := context.WithTimeout(ctx, c.operationTimeout)
	defer cancel()
	for {
		service, err := c.Get(ctx, kind, id)
		if IsNotFound(err) {
			return nil
		}
		if err != nil && !IsTransient(err) {
			return err
		}
		if err == nil && service.State == "error" {
			return fmt.Errorf("service %s entered the error state during deletion: %s", id, compactJSON(service.Status))
		}
		if err := sleepContext(ctx, c.pollInterval); err != nil {
			return fmt.Errorf("service %s was not deleted within %s: %w", id, c.operationTimeout, err)
		}
	}
}

func IsNotFound(err error) bool {
	var apiError *APIError
	return errors.As(err, &apiError) && apiError.StatusCode == http.StatusNotFound
}

func IsTransient(err error) bool {
	var transport *transportError
	if errors.As(err, &transport) {
		return true
	}
	var apiError *APIError
	if !errors.As(err, &apiError) {
		return false
	}
	switch apiError.StatusCode {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func (c *Client) getWithRetry(ctx context.Context, endpoint *url.URL, target any) error {
	var lastErr error
	for attempt := 1; attempt <= connectRetries; attempt++ {
		request, err := c.newRequest(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return err
		}
		lastErr = c.do(request, target)
		if lastErr == nil || !IsTransient(lastErr) || attempt == connectRetries {
			return lastErr
		}
		if err := sleepContext(ctx, time.Duration(attempt)*250*time.Millisecond); err != nil {
			return err
		}
	}
	return lastErr
}

func (c *Client) mutate(ctx context.Context, method string, endpoint *url.URL, body any, kind Kind) (*Service, error) {
	request, err := c.newRequest(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	var service Service
	if err := c.do(request, &service); err != nil {
		return nil, err
	}
	if service.Provider != string(kind) {
		return nil, fmt.Errorf("API returned provider %s for %s request", service.Provider, kind)
	}
	return &service, nil
}

func (c *Client) newRequest(ctx context.Context, method string, endpoint *url.URL, body any) (*http.Request, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint.String(), reader)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+c.apiKey)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if c.userAgent != "" {
		request.Header.Set("User-Agent", c.userAgent)
	}
	return request, nil
}

func (c *Client) do(request *http.Request, target any) error {
	response, err := c.http.Do(request)
	if err != nil {
		return &transportError{err: err}
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 4*1024*1024))
	if err != nil {
		return fmt.Errorf("read HeteroCloud API response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return decodeAPIError(response.StatusCode, body)
	}
	if len(body) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("decode HeteroCloud API response: %w", err)
	}
	return nil
}

func decodeAPIError(status int, body []byte) error {
	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && envelope.Error.Message != "" {
		return &APIError{StatusCode: status, Code: envelope.Error.Code, Message: envelope.Error.Message}
	}
	message := strings.TrimSpace(string(body))
	if len(message) > 512 {
		message = message[:512]
	}
	if message == "" {
		message = http.StatusText(status)
	}
	return &APIError{StatusCode: status, Code: "unexpected_response", Message: message}
}

func (c *Client) collectionURL(kind Kind) (*url.URL, error) {
	var suffix string
	switch kind {
	case KindFlow:
		suffix = "realtime/services"
	case KindFlash:
		suffix = "flash/services"
	case KindSyouyu:
		suffix = "syouyu/buckets"
	default:
		return nil, fmt.Errorf("unsupported service kind %q", kind)
	}
	return c.endpoint.Parse(fmt.Sprintf("api/v1/organizations/%s/%s", url.PathEscape(c.organizationID), suffix))
}

func (c *Client) serviceURL(kind Kind, id string) (*url.URL, error) {
	collection, err := c.collectionURL(kind)
	if err != nil {
		return nil, err
	}
	collection.Path += "/" + url.PathEscape(id)
	return collection, nil
}

func compactJSON(value json.RawMessage) string {
	var compact bytes.Buffer
	if json.Compact(&compact, value) == nil {
		return compact.String()
	}
	return "null"
}

func sleepContext(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
