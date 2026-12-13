// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package openai is the dictation's speech-to-text service
// (dictation.Transcriber): the OpenAI-compatible transcription request,
// POST {base}/audio/transcriptions with the recording, the model and the
// language as multipart form, which OpenAI, Mistral, Groq and servers of
// one's own (whisper.cpp, faster-whisper) take alike. It goes out on the
// egress client's transcription client (docs/adr/0013-egress.md).
package openai

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation"
)

// Client is dictation.Transcriber over one http.Client.
type Client struct{ http *http.Client }

// New returns the client on c, the egress client's Transcriptions.
func New(c *http.Client) *Client { return &Client{http: c} }

var _ dictation.Transcriber = (*Client)(nil)

// answer is the part of the service's JSON answer Aiyori reads.
type answer struct {
	Text string `json:"text"`
}

// Transcribe implements dictation.Transcriber. The key goes as a bearer
// token only when one is stored; an error names the status alone, never
// the answer, which could repeat what was said.
func (c *Client) Transcribe(ctx context.Context, r dictation.Request) (string, error) {
	body, contentType, err := form(r)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.BaseURL+"/audio/transcriptions", body)
	if err != nil {
		return "", fmt.Errorf("%w: %w", egress.ErrBlocked, err)
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	if r.Key != "" {
		req.Header.Set("Authorization", "Bearer "+r.Key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", egress.Blocked(withoutURL(err))
	}
	defer func() { _ = resp.Body.Close() }() // read to its limit; nothing to report
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("transcription: status %d", resp.StatusCode)
	}
	var a answer
	if err := json.UnmarshalRead(resp.Body, &a); err != nil {
		return "", errors.New("transcription: the answer is no JSON with a text")
	}
	return a.Text, nil
}

// form is the multipart body: the file named after its format, which the
// services read it from, the model, the language when known, and the
// format json, the one every such service answers.
func form(r dictation.Request) (*bytes.Buffer, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="recording.`+r.Format.Ext+`"`)
	h.Set("Content-Type", r.Format.ContentType)
	part, err := w.CreatePart(h)
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(r.Audio); err != nil {
		return nil, "", err
	}
	fields := [][2]string{{"model", r.Model}, {"response_format", "json"}}
	if r.Language != "" {
		fields = append(fields, [2]string{"language", r.Language})
	}
	for _, f := range fields {
		if err := w.WriteField(f[0], f[1]); err != nil {
			return nil, "", err
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return &buf, w.FormDataContentType(), nil
}

// withoutURL drops the request's URL from a client's error: the log gets
// the error, and an admin's address may carry a path they keep to
// themselves.
func withoutURL(err error) error {
	if u, ok := errors.AsType[*url.Error](err); ok {
		return fmt.Errorf("transcription: %s: %w", u.Op, u.Err)
	}
	return err
}
