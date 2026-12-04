// SPDX-License-Identifier: Apache-2.0

package mcpwire

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func written(t *testing.T, write func(w http.ResponseWriter)) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	write(rec)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s: %v", rec.Body, err)
	}
	return out
}

func TestWriteStampsAModernResult(t *testing.T) {
	id := json.RawMessage(`1`)
	tool, _ := ToolResult(map[string]string{"state": "<running>"})
	for name, c := range map[string]struct {
		result any
		want   string // resultType through a Modern writer
	}{
		"a map":           {map[string]any{"tools": []string{}}, "complete"},
		"a tool result":   {tool, "complete"},
		"a built content": {ImageResult("shot", "image/png", []byte{1}), "complete"},
		"a struct": {struct {
			Task string `json:"task"`
		}{"x"}, "complete"},
		"a result that names its own": {map[string]any{"resultType": "input_required", "inputRequests": map[string]any{}}, "input_required"},
	} {
		t.Run(name, func(t *testing.T) {
			legacy := written(t, func(w http.ResponseWriter) { Write(w, id, c.result, nil) })
			if _, has := legacy["result"].(map[string]any)["resultType"]; has && c.want == "complete" {
				t.Fatalf("a legacy result carries resultType: %v", legacy)
			}
			modern := written(t, func(w http.ResponseWriter) { Write(ModernWriter(w), id, c.result, nil) })
			if got := modern["result"].(map[string]any)["resultType"]; got != c.want {
				t.Fatalf("resultType %v, want %s: %v", got, c.want, modern)
			}
		})
	}
	t.Run("the rest of the result is unchanged", func(t *testing.T) {
		modern := written(t, func(w http.ResponseWriter) { Write(ModernWriter(w), id, tool, nil) })
		res := modern["result"].(map[string]any)
		if res["structuredContent"].(map[string]any)["state"] != "<running>" || res["content"].([]any)[0].(map[string]any)["text"] != `{"state":"<running>"}` {
			t.Fatalf("result %v", res)
		}
	})
	t.Run("an error is not stamped", func(t *testing.T) {
		out := written(t, func(w http.ResponseWriter) {
			Write(ModernWriter(w), id, nil, &Error{Code: MethodNotFound, Message: "no"})
		})
		if _, has := out["result"]; has || out["error"].(map[string]any)["code"] != float64(MethodNotFound) {
			t.Fatalf("%v", out)
		}
	})
	t.Run("a result that is no object is left alone", func(t *testing.T) {
		out := written(t, func(w http.ResponseWriter) { Write(ModernWriter(w), id, []int{1}, nil) })
		if _, ok := out["result"].([]any); !ok {
			t.Fatalf("%v", out)
		}
	})
}

func TestWriteList(t *testing.T) {
	id := json.RawMessage(`1`)
	list := map[string]any{"tools": []string{"task"}}
	legacy := written(t, func(w http.ResponseWriter) { WriteList(w, id, list) })["result"].(map[string]any)
	if len(legacy) != 1 {
		t.Fatalf("a legacy list gained fields: %v", legacy)
	}
	modern := written(t, func(w http.ResponseWriter) { WriteList(ModernWriter(w), id, list) })["result"].(map[string]any)
	if modern["ttlMs"] != float64(ListTTLMs) || modern["cacheScope"] != "private" || modern["resultType"] != "complete" || modern["tools"] == nil {
		t.Fatalf("a modern list: %v", modern)
	}
	if len(list) != 1 {
		t.Fatalf("WriteList changed its argument: %v", list)
	}
}

func TestIsModern(t *testing.T) {
	rec := httptest.NewRecorder()
	w := ModernWriter(rec)
	if IsModern(rec) || !IsModern(w) {
		t.Fatal("IsModern")
	}
	w.WriteHeader(http.StatusNotFound)
	// A response controller reaches the writer underneath.
	if err := http.NewResponseController(w).Flush(); err != nil {
		t.Fatalf("the wrapper hides the writer: %v", err)
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}
