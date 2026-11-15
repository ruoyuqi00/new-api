package interactioncapture

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

type ClientConfig struct {
	Endpoint      string
	HTTPClient    *http.Client
	Window        Window
	QueueBytes    int64
	MaxEventBytes int
	StatsPath     string
}

type ClientStats struct {
	Started     int64            `json:"started"`
	InFlight    int64            `json:"in_flight"`
	WindowStart time.Time        `json:"window_start"`
	WindowEnd   time.Time        `json:"window_end"`
	Delivered   int64            `json:"delivered"`
	Enqueued    int64            `json:"enqueued"`
	Pending     int64            `json:"pending"`
	Observed    int64            `json:"observed"`
	Dropped     map[string]int64 `json:"dropped"`
	Closed      bool             `json:"closed"`
}

type Client struct {
	mu       sync.Mutex
	cfg      ClientConfig
	queue    chan Event
	done     chan struct{}
	bytes    int64
	stats    ClientStats
	closed   bool
	statsErr error
}

func NewClient(cfg ClientConfig) (*Client, error) {
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("capture requires HTTPS origin")
	}
	if cfg.HTTPClient == nil || cfg.QueueBytes <= 0 || cfg.MaxEventBytes <= 0 || cfg.StatsPath == "" || !cfg.Window.End.After(cfg.Window.Start) || cfg.Window.End.Sub(cfg.Window.Start) > 24*time.Hour {
		return nil, ErrInvalid
	}
	c := &Client{cfg: cfg, queue: make(chan Event, 256), done: make(chan struct{}), stats: ClientStats{WindowStart: cfg.Window.Start, WindowEnd: cfg.Window.End, Dropped: map[string]int64{}}}
	if err := c.writeStats(); err != nil {
		return nil, err
	}
	go c.run()
	return c, nil
}

func (c *Client) Active(t time.Time) bool { return c.cfg.Window.Contains(t) }
func (c *Client) Begin()                  { c.mu.Lock(); c.stats.Started++; c.stats.InFlight++; c.mu.Unlock() }
func (c *Client) End() {
	c.mu.Lock()
	if c.stats.InFlight > 0 {
		c.stats.InFlight--
	}
	c.mu.Unlock()
}
func (c *Client) Drop(reason string) {
	c.mu.Lock()
	c.stats.Observed++
	c.stats.Dropped[reason]++
	c.mu.Unlock()
}

func (c *Client) Publish(e Event) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stats.Observed++
	if c.closed {
		c.stats.Dropped["closed"]++
		return false
	}
	if !c.Active(e.Timestamp) {
		c.stats.Dropped["outside_window"]++
		return false
	}
	if ValidateEvent(e) != nil {
		c.stats.Dropped["invalid"]++
		return false
	}
	if e.EventID == "" {
		nonce := make([]byte, 16)
		if _, err := rand.Read(nonce); err != nil {
			c.stats.Dropped["randomness_unavailable"]++
			return false
		}
		e.EventID = hex.EncodeToString(nonce)
	}
	if e.RequestText != "" || e.InputBytes == 0 {
		e.InputBytes = int64(len([]byte(e.RequestText)))
	}
	if e.ResponseText != "" || e.OutputBytes == 0 {
		e.OutputBytes = int64(len([]byte(e.ResponseText)))
	}
	size := e.InputBytes + e.OutputBytes + 1024
	if size > int64(c.cfg.MaxEventBytes) {
		c.stats.Dropped["event_limit"]++
		return false
	}
	if c.bytes+size > c.cfg.QueueBytes {
		c.stats.Dropped["queue_full"]++
		return false
	}
	select {
	case c.queue <- e:
		c.bytes += size
		c.stats.Enqueued++
		c.stats.Pending++
		return true
	default:
		c.stats.Dropped["queue_full"]++
		return false
	}
}

func (c *Client) Stats() ClientStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.stats
	out.Dropped = map[string]int64{}
	for k, v := range c.stats.Dropped {
		out.Dropped[k] = v
	}
	return out
}

func (c *Client) writeStats() error {
	raw, err := common.Marshal(c.Stats())
	if err != nil {
		return err
	}
	return atomicWrite(c.cfg.StatsPath, raw)
}

func (c *Client) send(events []Event) {
	raw, err := common.Marshal(events)
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.Endpoint+"/v1/events", bytes.NewReader(raw))
		if e != nil {
			err = e
		} else {
			req.Header.Set("Content-Type", "application/json")
			resp, e := c.cfg.HTTPClient.Do(req)
			if e != nil {
				err = e
			} else {
				_ = resp.Body.Close()
				if resp.StatusCode != http.StatusAccepted {
					err = errors.New("collector rejected batch")
				}
			}
		}
	}
	c.mu.Lock()
	for _, e := range events {
		c.bytes -= e.InputBytes + e.OutputBytes + 1024
		c.stats.Pending--
	}
	if err != nil {
		c.stats.Dropped["delivery_failed"] += int64(len(events))
	} else {
		c.stats.Delivered += int64(len(events))
	}
	c.mu.Unlock()
}

func (c *Client) run() {
	defer close(c.done)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	batch := make([]Event, 0, 64)
	var batchBytes int64
	flush := func() {
		if len(batch) > 0 {
			c.send(batch)
			batch = batch[:0]
			batchBytes = 0
		}
		if err := c.writeStats(); err != nil {
			c.mu.Lock()
			c.statsErr = err
			c.mu.Unlock()
		}
	}
	for {
		select {
		case event, ok := <-c.queue:
			if !ok {
				flush()
				return
			}
			date := event.Timestamp.UTC().Format("2006-01-02")
			if len(batch) > 0 && (date != batch[0].Timestamp.UTC().Format("2006-01-02") || batchBytes+event.InputBytes+event.OutputBytes > 8<<20) {
				flush()
			}
			batch = append(batch, event)
			batchBytes += event.InputBytes + event.OutputBytes
			if len(batch) == 64 {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (c *Client) Close() error {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		close(c.queue)
	}
	c.mu.Unlock()
	<-c.done
	c.mu.Lock()
	c.stats.Closed = true
	c.mu.Unlock()
	if err := c.writeStats(); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.statsErr
}
