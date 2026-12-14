// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package icap

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http/httputil"
	"net/textproto"
	"strconv"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/chat/files"
)

// fingerprint is a body's length and SHA-256, to know a body handed
// back as the file that was sent.
type fingerprint struct {
	size int64
	sum  []byte
}

// answer is the scanner's verdict and, for a 2xx it handed back, the
// fingerprint of the body, which is clean only as the file sent.
type answer struct {
	verdict files.Verdict
	echo    *fingerprint
}

// read reads the scanner's answer up to its verdict.
func read(r *bufio.Reader) (answer, error) {
	tp := textproto.NewReader(r)
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return answer{}, fmt.Errorf("icap: read the answer: %w", err)
		}
		status, err := statusOf(line, "ICAP/1.0 ")
		if err != nil {
			return answer{}, err
		}
		header, err := tp.ReadMIMEHeader()
		if err != nil {
			return answer{}, fmt.Errorf("icap: read the answer's headers: %w", err)
		}
		switch status {
		case 100:
			continue // no preview was asked for; a scanner that says so anyway says more
		case 204:
			return answer{}, nil
		case 200:
			if threat, found := infection(header); found {
				return answer{verdict: files.Verdict{Infected: true, Threat: threat}}, nil
			}
			return encapsulated(r, header.Get("Encapsulated"))
		}
		return answer{}, fmt.Errorf("icap: status %d", status)
	}
}

// statusOf is the status of a status line of the protocol prefix.
func statusOf(line, prefix string) (int, error) {
	rest, ok := strings.CutPrefix(line, prefix)
	if !ok || len(rest) < 3 {
		return 0, errors.New("icap: the answer is no ICAP/1.0 one")
	}
	status, err := strconv.Atoi(rest[:3])
	if err != nil {
		return 0, errors.New("icap: the answer has no status")
	}
	return status, nil
}

// infection is what a scanner names in the headers vendors use:
// X-Infection-Found ("Type=0; Resolution=2; Threat=Eicar;"), X-Virus-ID
// and X-Violations-Found.
func infection(h textproto.MIMEHeader) (string, bool) {
	if v := h.Get("X-Infection-Found"); v != "" {
		for part := range strings.SplitSeq(v, ";") {
			if name, ok := strings.CutPrefix(strings.TrimSpace(part), "Threat="); ok {
				return strings.TrimSpace(name), true
			}
		}
		return "", true
	}
	if v := h.Get("X-Virus-ID"); v != "" {
		return strings.TrimSpace(v), true
	}
	if v := h.Get("X-Violations-Found"); v != "" {
		return "", true
	}
	return "", false
}

// encapsulated judges the HTTP response a 200 carries: one that is no
// 2xx is the page a scanner puts in a blocked file's place; a 2xx is clean
// only with the file handed back unchanged, which exchange checks by the
// fingerprint of the body that follows. An answer without one is no
// verdict.
func encapsulated(r *bufio.Reader, header string) (answer, error) {
	start, end, bodyAt, err := responseHeaders(header)
	if err != nil {
		return answer{}, err
	}
	part := make([]byte, end)
	if _, err := io.ReadFull(r, part); err != nil {
		return answer{}, fmt.Errorf("icap: read the encapsulated response: %w", err)
	}
	line, _, _ := strings.Cut(string(part[start:]), "\r\n")
	fields := strings.Fields(line)
	if len(fields) < 2 || !strings.HasPrefix(fields[0], "HTTP/") {
		return answer{}, errors.New("icap: the encapsulated response has no status")
	}
	status, err := strconv.Atoi(fields[1])
	if err != nil {
		return answer{}, errors.New("icap: the encapsulated response has no status")
	}
	if status < 200 || status > 299 {
		return answer{verdict: files.Verdict{Infected: true}}, nil
	}
	if !bodyAt {
		return answer{}, errors.New("icap: the scanner changed the file without naming a threat")
	}
	sum := sha256.New()
	n, err := io.Copy(sum, httputil.NewChunkedReader(r))
	if err != nil {
		return answer{}, fmt.Errorf("icap: read the body handed back: %w", err)
	}
	return answer{echo: &fingerprint{size: n, sum: sum.Sum(nil)}}, nil
}

// responseHeaders is where the encapsulated response's headers start and
// end, by the Encapsulated header (res-hdr=0, res-body=123): the next
// section after res-hdr ends them. body says a res-body follows them.
func responseHeaders(header string) (start, end int, body bool, err error) {
	offsets := map[string]int{}
	for part := range strings.SplitSeq(header, ",") {
		name, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		n, err := strconv.Atoi(value)
		if !ok || err != nil || n < 0 {
			return 0, 0, false, errors.New("icap: the Encapsulated header is malformed")
		}
		offsets[name] = n
	}
	start, ok := offsets["res-hdr"]
	if !ok {
		return 0, 0, false, errors.New("icap: a 200 without an encapsulated response")
	}
	end = -1
	for name, n := range offsets {
		if name != "res-hdr" && n > start && (end < 0 || n < end) {
			end = n
		}
	}
	if end < 0 || end > maxHeaderPart {
		return 0, 0, false, errors.New("icap: the encapsulated response has no end")
	}
	at, body := offsets["res-body"]
	return start, end, body && at == end, nil
}
