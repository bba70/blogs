package sync

import "regexp"

var externalIDPattern = regexp.MustCompile(`^[0-9]{1,30}$`)

func transition(a Attempt, j Job, e Event, result *Result) (Attempt, error) {
	if result != nil {
		switch result.Status {
		case "succeeded":
			if j.Kind != "export" || j.OutputMode != "deploy" || a.Phase != "external_saved" || !result.Verified || a.ExternalID == "" || e.ExternalID != a.ExternalID {
				return a, ErrConflict
			}
		case "failed", "waiting_login", "needs_attention":
			if a.WriteStarted {
				return a, ErrUnsafeRetry
			}
		case "unknown":
			if !a.WriteStarted || a.ExternalID != "" {
				return a, ErrConflict
			}
		case "saved_unverified":
			if !a.WriteStarted || a.ExternalID == "" || e.ExternalID != a.ExternalID {
				return a, ErrConflict
			}
		default:
			return a, ErrInvalid
		}
		a.Phase = "finished"
		return a, nil
	}
	switch e.Type {
	case "started":
		if a.Phase != "claimed" {
			return a, ErrConflict
		}
		a.Phase = "started"
	case "write_intent":
		if a.Phase != "started" || j.OutputMode != "deploy" || j.Kind != "export" {
			return a, ErrConflict
		}
		a.Phase = "write_intent"
		a.WriteStarted = true
	case "external_saved":
		if a.Phase != "write_intent" || !externalIDPattern.MatchString(e.ExternalID) {
			return a, ErrConflict
		}
		a.Phase = "external_saved"
		a.ExternalID = e.ExternalID
	case "progress":
	default:
		return a, ErrInvalid
	}
	return a, nil
}
