// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports

// EventUpdated tells the admins, each on their own topic, that an import
// changed: it was uploaded, read, started, came further, ended or was
// deleted. It names the import only; the web app refetches it.
const EventUpdated = "import.updated"
