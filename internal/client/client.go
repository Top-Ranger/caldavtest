package client

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"time"

	"caldavtest/internal/config"
)

type Request struct {
	Method  string
	Path    string
	Body    []byte
	Headers map[string]string
}

type Response struct {
	Status  int
	Headers http.Header
	Body    []byte
}

type LoggedExchange struct {
	Request  Request
	Response Response
}

type Client struct {
	base    string
	http    *http.Client
	user    string
	pass    string
	log     []LoggedExchange
	retries int
}

func New(cfg config.ClientConfig) (*Client, error) {
	if cfg.Server == "" {
		return nil, fmt.Errorf("server URL is empty")
	}
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: cfg.Insecure},
	}
	return &Client{
		base: cfg.Server,
		http: &http.Client{
			Transport: tr,
			Timeout:   cfg.Timeout,
		},
		user:    cfg.User,
		pass:    cfg.Password,
		retries: 3,
	}, nil
}

func (c *Client) Do(ctx context.Context, req Request) (*Response, error) {
	var lastErr error
	for attempt := 0; attempt <= c.retries; attempt++ {
		resp, err := c.doOnce(ctx, req)
		if err == nil && resp.Status < 500 {
			c.log = append(c.log, LoggedExchange{Request: req, Response: *resp})
			return resp, nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("status %d", resp.Status)
		}
		if attempt < c.retries {
			time.Sleep(time.Duration(attempt+1) * 500 * time.Millisecond)
		}
	}
	return nil, lastErr
}

func (c *Client) doOnce(ctx context.Context, req Request) (*Response, error) {
	url := c.base + req.Path
	httpReq, err := http.NewRequestWithContext(ctx, req.Method, url, bytes.NewReader(req.Body))
	if err != nil {
		return nil, err
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}
	if req.Body != nil && httpReq.Header.Get("Content-Type") == "" {
		httpReq.Header.Set("Content-Type", "application/xml; charset=utf-8")
	}
	auth := base64.StdEncoding.EncodeToString([]byte(c.user + ":" + c.pass))
	httpReq.Header.Set("Authorization", "Basic "+auth)

	httpResp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer httpResp.Body.Close()
	body, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return nil, err
	}
	return &Response{Status: httpResp.StatusCode, Headers: httpResp.Header, Body: body}, nil
}

func (c *Client) Log() []LoggedExchange {
	out := make([]LoggedExchange, len(c.log))
	copy(out, c.log)
	return out
}
