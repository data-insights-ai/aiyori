// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import "github.com/data-insights-ai/aiyori/internal/chat"

// quarantined says the malware scanner blocked a file: the export keeps
// its bytes as evidence, apart and under a name no system runs.
func quarantined(a chat.Attachment) bool { return a.State == chat.AttachmentBlocked }

// QuarantineSuffix ends a blocked file's name in an export, so that no
// system opens or runs it by its extension.
const QuarantineSuffix = ".quarantined"

func quarantineName(a chat.Attachment) string { return SafeName(a.Name) + QuarantineSuffix }

// scanOf is what the malware scanner made of a file, as custom fields of
// its event named after the file (RSMF's attachment has none): its state,
// the scan's result and the threat it found.
func scanOf(a chat.Attachment) []RSMFCustom {
	id := rsmfFile(a)
	out := []RSMFCustom{{Name: id + ".state", Value: string(a.State)}}
	if a.Scan != chat.ScanNone {
		out = append(out, RSMFCustom{Name: id + ".scan", Value: string(a.Scan)})
	}
	if a.Threat != "" {
		out = append(out, RSMFCustom{Name: id + ".threat", Value: a.Threat})
	}
	return out
}

// rsmfFile is a file's name in rsmf.zip: unique by its id.
func rsmfFile(a chat.Attachment) string {
	if quarantined(a) {
		return a.ID.String() + "-" + quarantineName(a)
	}
	return a.ID.String() + "-" + SafeName(a.Name)
}
