// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package zoom

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// recordings is the answer of GET /meetings/{id}/recordings.
type recordings struct {
	ID       int64           `json:"id"`
	UUID     string          `json:"uuid"`
	Topic    string          `json:"topic"`
	Start    time.Time       `json:"start_time"`
	Duration int             `json:"duration"`
	Files    []recordingFile `json:"recording_files"`
}

type recordingFile struct {
	Type        string `json:"file_type"`
	Status      string `json:"status"`
	DownloadURL string `json:"download_url"`
}

// Transcript implements meetings.Client: the meeting's cloud
// recordings, then its transcript file, downloaded with the same token
// and only from Zoom's own hosts. No transcript file yet, or one Zoom
// still processes, is ErrTranscriptPending.
func (c *Client) Transcript(ctx context.Context, access, meeting string) (meetings.Transcript, error) {
	var r recordings
	if err := c.get(ctx, access, c.api+"/meetings/"+meetingPath(meeting)+"/recordings", &r); err != nil {
		return meetings.Transcript{}, err
	}
	i := slices.IndexFunc(r.Files, func(f recordingFile) bool { return f.Type == "TRANSCRIPT" })
	if i < 0 || r.Files[i].Status != "" && r.Files[i].Status != "completed" {
		return meetings.Transcript{}, meetings.ErrTranscriptPending
	}
	if !c.fromZoom(r.Files[i].DownloadURL) {
		return meetings.Transcript{}, fmt.Errorf("%w: the transcript is not on a Zoom host", meetings.ErrNoTranscript)
	}
	vtt, err := c.download(ctx, access, r.Files[i].DownloadURL)
	if err != nil {
		return meetings.Transcript{}, err
	}
	return meetings.Transcript{Meeting: strconv.FormatInt(r.ID, 10), Instance: r.UUID, Topic: r.Topic, Start: r.Start, Minutes: r.Duration, VTT: vtt}, nil
}

func (c *Client) download(ctx context.Context, access, target string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, blocked(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := statusError(resp.StatusCode); err != nil {
		return nil, err
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, blocked(err)
	}
	return body, nil
}

// fromZoom reports whether a download URL is https on Zoom's hosts: the
// bearer token goes nowhere else.
func (c *Client) fromZoom(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return false
	}
	host := u.Hostname()
	return slices.ContainsFunc(c.downloadHosts, func(h string) bool { return host == h || strings.HasSuffix(host, "."+h) })
}

// meetingPath writes a meeting's ID or instance UUID into the path; Zoom
// asks for a UUID that starts with "/" or holds "//" encoded twice.
func meetingPath(meeting string) string {
	if strings.HasPrefix(meeting, "/") || strings.Contains(meeting, "//") {
		return url.PathEscape(url.PathEscape(meeting))
	}
	return url.PathEscape(meeting)
}
