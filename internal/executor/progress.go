package executor

import "encoding/json"

// progressDetail renders the bounded detail object the platform projects into a
// browser action. Only the tool name travels: an argument, path or command line
// from the model never reaches the delivery panel, and the platform falls back to
// a generic label whenever a summary looks sensitive.
func progressDetail(tool string) json.RawMessage {
	body, err := json.Marshal(map[string]string{"tool": tool})
	if err != nil {
		return nil
	}
	return body
}
