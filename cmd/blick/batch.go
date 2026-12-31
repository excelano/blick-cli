// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

const (
	batchSize  = 20 // the most Graph takes in one call
	batchTries = 4
)

// batchWait pauses before asking again for what Graph throttled.
var batchWait = time.Sleep

// batchRequest is one write, sent alone or inside a batch. URL is relative to
// the Graph root.
type batchRequest struct {
	Method string
	URL    string
	Body   any
}

// sendAll sends the writes and answers one error, or nil, for each.
func (g *GraphClient) sendAll(requests []batchRequest) []error {
	if len(requests) != 1 {
		return g.batch(requests)
	}
	r := requests[0]
	if r.Method == http.MethodPatch {
		return []error{g.patch(r.URL, r.Body)}
	}
	_, err := g.post(r.URL, r.Body)
	return []error{err}
}

// batch sends the writes twenty at a time and answers one error, or nil, for
// each. A mailbox takes only a few writes at once, so Graph can throttle part
// of a batch; that part is asked for again after the wait it names.
func (g *GraphClient) batch(requests []batchRequest) []error {
	errs := make([]error, len(requests))
	for start := 0; start < len(requests); start += batchSize {
		var waiting []int
		for i := start; i < min(start+batchSize, len(requests)); i++ {
			waiting = append(waiting, i)
		}
		for try := 1; len(waiting) > 0; try++ {
			throttled, wait, err := g.sendBatch(requests, waiting, errs)
			if err != nil {
				for _, i := range waiting {
					errs[i] = err
				}
				break
			}
			if len(throttled) == 0 || try == batchTries {
				break
			}
			batchWait(wait)
			waiting = throttled
		}
	}
	return errs
}

// sendBatch sends the writes at the given places in one call and records how
// each went. It answers the places Graph throttled and how long to wait.
func (g *GraphClient) sendBatch(requests []batchRequest, places []int, errs []error) (throttled []int, wait time.Duration, err error) {
	type entry struct {
		ID      string            `json:"id"`
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Body    any               `json:"body"`
	}
	entries := make([]entry, len(places))
	for n, i := range places {
		r := requests[i]
		entries[n] = entry{strconv.Itoa(i), r.Method, r.URL, map[string]string{"Content-Type": "application/json"}, r.Body}
		errs[i] = fmt.Errorf("Microsoft did not answer")
	}
	data, err := g.post("/$batch", map[string]any{"requests": entries})
	if err != nil {
		return nil, 0, err
	}
	var result struct {
		Responses []struct {
			ID      string            `json:"id"`
			Status  int               `json:"status"`
			Headers map[string]string `json:"headers"`
			Body    struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"body"`
		} `json:"responses"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, 0, err
	}
	wait = time.Second
	for _, r := range result.Responses {
		i, err := strconv.Atoi(r.ID)
		if err != nil || i < 0 || i >= len(errs) {
			continue
		}
		if r.Status >= 200 && r.Status < 300 {
			errs[i] = nil
			continue
		}
		reason := r.Body.Error.Message
		if reason == "" {
			reason = http.StatusText(r.Status)
		}
		errs[i] = fmt.Errorf("%s", reason)
		if r.Status == http.StatusTooManyRequests || r.Status == http.StatusServiceUnavailable {
			throttled = append(throttled, i)
			if seconds, err := strconv.Atoi(r.Headers["Retry-After"]); err == nil {
				wait = min(max(wait, time.Duration(seconds)*time.Second), 30*time.Second)
			}
		}
	}
	return throttled, wait, nil
}
