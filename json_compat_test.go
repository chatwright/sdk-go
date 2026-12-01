package sdk_test

import (
	"bytes"
	jsonv1 "encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	sdk "chatwright.dev/sdk"
)

type customJSON struct{}

func (customJSON) MarshalJSON() ([]byte, error) { return []byte(`{"z":"<>&","a":null}`), nil }

type compatWriter struct {
	short bool
	err   error
	calls []string
}

func (w *compatWriter) Write(p []byte) (int, error) {
	w.calls = append(w.calls, string(p))
	n := len(p)
	if w.short {
		n /= 2
	}
	return n, w.err
}

func TestBundleWriteLegacyCompatibility(t *testing.T) {
	rich := goldenBundle()
	rich.Metadata.ChatwrightVersion = "<>&\u2028\u2029\xff"
	rich.Runs[0].Actors[0].PlatformIdentities["z-platform"] = sdk.PlatformIdentity{Username: "<>&"}
	goal := rich.Runs[0].Parts[0].AIGoal
	goal.Report.Cost = 0
	goal.Report.Elapsed = time.Duration(math.MaxInt64)
	goal.Goal.Budgets.MaxDuration = 1250 * time.Millisecond
	goal.Evidence[0].Params = map[string]any{
		"z":   []any{nil, jsonv1.Number("9007199254740993"), customJSON{}},
		"a":   map[string]any{"nilSlice": []string(nil), "nilMap": map[string]string(nil)},
		"raw": jsonv1.RawMessage(`{"b": 2, "a": "<>&"}`),
	}
	failure := errors.New("writer failed")
	for name, b := range map[string]sdk.Bundle{"empty": {Format: sdk.FormatV1}, "golden": goldenBundle(), "rich": rich} {
		for _, mode := range []struct {
			name  string
			short bool
			err   error
		}{
			{name: "success"}, {name: "error", err: failure},
			{name: "partial error", short: true, err: failure}, {name: "short write", short: true},
		} {
			t.Run(name+"/"+mode.name, func(t *testing.T) {
				encoded, err := jsonv1.MarshalIndent(b, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				want := string(append(encoded, '\n'))
				w := &compatWriter{short: mode.short, err: mode.err}
				err = sdk.Write(w, b)
				if !errors.Is(err, mode.err) {
					t.Fatalf("writer error changed: %v", err)
				}
				if len(w.calls) != 1 || w.calls[0] != want {
					t.Fatalf("writer framing/bytes changed: got %q, want %q", w.calls, want)
				}
			})
		}
	}
}

func TestBundleEncodeErrorsRetainLegacyTypes(t *testing.T) {
	for name, value := range map[string]any{"NaN": math.NaN(), "unsupported": func() {}, "invalid raw": jsonv1.RawMessage(`{`)} {
		t.Run(name, func(t *testing.T) {
			b := goldenBundle()
			b.Runs[0].Parts[0].AIGoal.Evidence[0].Params = map[string]any{"value": value}
			_, legacyErr := jsonv1.MarshalIndent(b, "", "  ")
			var w bytes.Buffer
			err := sdk.Write(&w, b)
			assertLegacyError(t, err, legacyErr)
			if w.Len() != 0 {
				t.Fatal("encoding failure wrote partial output")
			}
		})
	}
}

func TestBundleReadLegacyCompatibility(t *testing.T) {
	for name, data := range map[string]string{
		"empty":                       `{"format":"` + sdk.FormatV1 + `","runs":null}`,
		"case and duplicate names":    `{"FORMAT":"ignored","format":"` + sdk.FormatV1 + `","unknown":true,"runs":null,"runs":[]}`,
		"duration and dynamic number": `{"format":"` + sdk.FormatV1 + `","runs":[{"parts":[{"kind":"ai-goal","aiGoal":{"report":{"elapsedNanoseconds":1250000000},"evidence":[{"params":{"large":9007199254740993}}]}}]}]}`,
		"invalid UTF8":                "{\"format\":\"" + sdk.FormatV1 + "\",\"metadata\":{\"chatwrightVersion\":\"\xff\"}}",
		"trailing value":              `{"format":"` + sdk.FormatV1 + `"} {}`,
		"syntax":                      `{`,
		"format type":                 `{"format":1}`,
		"runs type":                   `{"format":"` + sdk.FormatV1 + `","runs":1}`,
		"duration overflow":           `{"format":"` + sdk.FormatV1 + `","runs":[{"parts":[{"aiGoal":{"report":{"elapsedNanoseconds":9223372036854775808}}}]}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			var legacy sdk.Bundle
			legacyErr := jsonv1.Unmarshal([]byte(data), &legacy)
			got, err := sdk.Read(strings.NewReader(data))
			if legacyErr != nil {
				// Read probes format first, so that probe owns errors at that boundary.
				var probe struct {
					Format string `json:"format"`
				}
				if probeErr := jsonv1.Unmarshal([]byte(data), &probe); probeErr != nil {
					legacyErr = probeErr
				}
				assertLegacyError(t, err, legacyErr)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, legacy) {
				t.Fatalf("decoded value changed: got %#v, want %#v", got, legacy)
			}
		})
	}
}

func assertLegacyError(t *testing.T, got, legacy error) {
	t.Helper()
	if legacy == nil {
		t.Fatal("legacy fixture must fail")
	}
	inner := errors.Unwrap(got)
	if got == nil || reflect.TypeOf(inner) != reflect.TypeOf(legacy) || inner.Error() != legacy.Error() {
		t.Fatalf("legacy error changed: got %T %v, want wrapped %T %v", inner, got, legacy, legacy)
	}
	if !strings.HasPrefix(got.Error(), "bundle: ") {
		t.Fatalf("error context lost: %v", got)
	}
}
