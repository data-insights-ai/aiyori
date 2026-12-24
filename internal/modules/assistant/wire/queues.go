// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	answerjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering/jobs"
	commandjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/commands/jobs"
	searchjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings/jobs"
	feedbackjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback/jobs"
	jobqueue "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"
	sandboxjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/jobs"
	taskjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks/jobs"
	upkeepjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/upkeep/jobs"
)

// jobQueue is every part's job queue on one River client, which Use sets
// once it is built: what chat, the services and the sweeps enqueue on.
type jobQueue struct {
	*jobqueue.Client
	*answerjobs.AnswerQueue
	*commandjobs.CommandQueue
	*feedbackjobs.EvaluationQueue
	*sandboxjobs.SandboxQueue
	*taskjobs.LongJobQueue
	*searchjobs.QuestionQueue
	*upkeepjobs.UpkeepQueue
}

func newJobQueue() *jobQueue {
	c := &jobqueue.Client{}
	return &jobQueue{
		Client: c, AnswerQueue: &answerjobs.AnswerQueue{Client: c}, CommandQueue: &commandjobs.CommandQueue{Client: c},
		EvaluationQueue: &feedbackjobs.EvaluationQueue{Client: c},
		SandboxQueue:    &sandboxjobs.SandboxQueue{Client: c}, LongJobQueue: &taskjobs.LongJobQueue{Client: c},
		QuestionQueue: &searchjobs.QuestionQueue{Client: c}, UpkeepQueue: &upkeepjobs.UpkeepQueue{Client: c},
	}
}
