// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egresstest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/egress/egresstest"
)

// The fake answers 204 until told otherwise and keeps every request.
func TestTheSenderRecordsWhatItAnswers(t *testing.T) {
	var s egresstest.Sender
	if r, err := s.Send(t.Context(), egress.Request{URL: "https://a.example"}); err != nil || r.Status != 204 {
		t.Errorf("%+v %v", r, err)
	}
	s.Answer = func(egress.Request) (egress.Response, error) { return egress.Response{Status: 500}, nil }
	if r, _ := s.Send(t.Context(), egress.Request{URL: "https://b.example"}); r.Status != 500 || len(s.Requests()) != 2 {
		t.Errorf("%+v, %d requests", r, len(s.Requests()))
	}
}
