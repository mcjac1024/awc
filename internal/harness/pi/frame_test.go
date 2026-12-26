package pi

import (
	"encoding/json"
	"testing"
)

func TestToolExecutionFramesUnmarshal(t *testing.T) {
	var start frame
	if err := json.Unmarshal([]byte(`{"type":"tool_execution_start","toolCallId":"call_00_x","toolName":"bash","args":{"command":"ls"}}`), &start); err != nil {
		t.Fatalf("start: %v", err)
	}
	if start.Type != "tool_execution_start" || start.ToolName != "bash" {
		t.Fatalf("start frame = %+v", start)
	}
	var end frame
	if err := json.Unmarshal([]byte(`{"type":"tool_execution_end","toolCallId":"call_00_x","toolName":"bash","result":{"content":[]}}`), &end); err != nil {
		t.Fatalf("end: %v", err)
	}
	if end.Type != "tool_execution_end" || end.ToolName != "bash" {
		t.Fatalf("end frame = %+v", end)
	}
}
