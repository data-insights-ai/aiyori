// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

// The results the model reads when a call did not run.
const (
	resultDenied      = "A rule of this workspace does not allow this call. Do not try it again; tell the person if it matters."
	resultRefused     = "The person refused this call; it did not run."
	resultUnknown     = "There is no such tool."
	resultUnloaded    = "This tool is not loaded. Load it with load_tools first; you can call it with call_tool from your next step on."
	resultUnfound     = "This tool is not loaded. Find it with find_tools first; you can call it by its name from your next step on."
	resultRepeated    = "Calls of one step must have different ids; none of this step's calls ran."
	resultTooMany     = "This answer has made as many tool calls as it may; answer with what you have."
	resultLoadersOut  = "This answer has searched and loaded tools as often as it may; go on with the tools you have."
	resultTooLarge    = "This call is too large to wait for the person or a sandbox; it did not run. Make it smaller, or split it into several calls."
	resultInterrupted = "Aiyori was interrupted while this call ran. It may have run or not. Do not make it again before you checked that, or the person says so."
	resultNoAnswer    = "The call needs the person's confirmation, which cannot be asked for here."
)
