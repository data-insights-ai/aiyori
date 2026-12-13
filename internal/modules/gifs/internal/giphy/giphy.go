// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package giphy is the GIF search's provider GIPHY
// (gifs.Provider), reached through the egress client's GIF
// clients (docs/adr/0013-egress.md).
package giphy

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/gifs"
)

// GIPHY's hosts: the API answers searches, the media host serves the
// images. Both are public https hosts reached through the gif clients.
const (
	giphyAPI   = "https://api.giphy.com"
	giphyMedia = "https://media.giphy.com"
)

// Giphy is gifs.Provider for GIPHY. A search sends the key,
// the text, a limit and the rating "g", nothing about who asks: no
// random_id, no language, no referrer. Images come from GIPHY's media
// host by id, so a reader's request never names another URL.
type Giphy struct {
	search, media *http.Client
	api, host     string
}

// Option changes a Giphy; tests point it at their own servers.
type Option func(*Giphy)

// WithHosts replaces GIPHY's API and media hosts (https://…).
func WithHosts(api, media string) Option {
	return func(g *Giphy) { g.api, g.host = api, media }
}

// New returns the GIPHY provider on the egress client's GIF clients.
func New(c *egress.Client, opts ...Option) *Giphy {
	g := &Giphy{search: c.GifSearch(), media: c.GifMedia(), api: giphyAPI, host: giphyMedia}
	for _, opt := range opts {
		opt(g)
	}
	return g
}

// giphyAnswer is the part of a search answer Aiyori reads.
type giphyAnswer struct {
	Data []struct {
		ID     string `json:"id"`
		Title  string `json:"title"`
		Images struct {
			FixedHeight struct {
				Width  string `json:"width"`
				Height string `json:"height"`
			} `json:"fixed_height"`
		} `json:"images"`
	} `json:"data"`
}

// Search implements gifs.Provider.
func (g *Giphy) Search(ctx context.Context, key, query string, limit int) ([]gifs.Gif, error) {
	q := url.Values{"api_key": {key}, "q": {query}, "limit": {strconv.Itoa(limit)}, "rating": {"g"}}
	req, err := request(ctx, http.MethodGet, g.api+"/v1/gifs/search?"+q.Encode())
	if err != nil {
		return nil, withoutURL(err)
	}
	resp, err := g.search.Do(req)
	if err != nil {
		return nil, egress.Blocked(withoutURL(err))
	}
	defer func() { _ = resp.Body.Close() }() // read to its limit; nothing to report
	if resp.StatusCode != http.StatusOK {
		// The status only: the URL carries the key.
		return nil, fmt.Errorf("giphy search: status %d", resp.StatusCode)
	}
	var answer giphyAnswer
	if err := json.UnmarshalRead(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("giphy search: %w", err)
	}
	out := make([]gifs.Gif, 0, len(answer.Data))
	for _, d := range answer.Data {
		w, _ := strconv.Atoi(d.Images.FixedHeight.Width) // a size it lacks shows as 0
		h, _ := strconv.Atoi(d.Images.FixedHeight.Height)
		out = append(out, gifs.Gif{ID: d.ID, Title: d.Title, Width: w, Height: h})
	}
	return out, nil
}

// Image implements gifs.Provider: the rendition 200 pixels
// high, or its still, from GIPHY's media host, refused unless its bytes
// are a GIF of at most egress.MaxGifImage.
func (g *Giphy) Image(ctx context.Context, id string, still bool) (gifs.File, error) {
	file := "200.gif"
	if still {
		file = "200_s.gif"
	}
	req, err := request(ctx, http.MethodGet, g.host+"/media/"+url.PathEscape(id)+"/"+file)
	if err != nil {
		return gifs.File{}, err
	}
	resp, err := g.media.Do(req)
	if err != nil {
		return gifs.File{}, egress.Blocked(err)
	}
	if resp.StatusCode != http.StatusOK || resp.ContentLength > egress.MaxGifImage {
		_ = resp.Body.Close() // refused unread
		return gifs.File{}, fmt.Errorf("giphy image: status %d, length %d", resp.StatusCode, resp.ContentLength)
	}
	body := bufio.NewReaderSize(resp.Body, sniffLen)
	head, _ := body.Peek(sniffLen) // a shorter file is all head
	if http.DetectContentType(head) != "image/gif" {
		_ = resp.Body.Close() // refused
		return gifs.File{}, fmt.Errorf("giphy image: not a GIF")
	}
	// The client fails a read past egress.MaxGifImage, so an answer without its
	// length that runs over ends in an error, never a cut GIF a browser keeps.
	return gifs.File{Body: readCloser{Reader: body, Closer: resp.Body}, Length: max(resp.ContentLength, 0)}, nil
}

// withoutURL drops the request's URL from a client's error, as a search's
// URL carries the key and errors reach the log.
func withoutURL(err error) error {
	if u, ok := errors.AsType[*url.Error](err); ok {
		return fmt.Errorf("giphy search: %s: %w", u.Op, u.Err)
	}
	return err
}

// sniffLen is what HTTP's content sniffing reads.
const sniffLen = 512

// request builds a call; the client checks its URL as it sends it.
func request(ctx context.Context, method, raw string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, raw, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", egress.ErrBlocked, err)
	}
	return req, nil
}

type readCloser struct {
	io.Reader
	io.Closer
}
