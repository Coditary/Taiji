package builtin

import (
	"strings"
	"testing"
)

func TestParseGoTestJSONSuccess(t *testing.T) {
	in := `{"Action":"run","Package":"pkg/a","Test":"TestFoo"}
{"Action":"output","Package":"pkg/a","Test":"TestFoo","Output":"=== RUN   TestFoo\n"}
{"Action":"pass","Package":"pkg/a","Test":"TestFoo","Elapsed":0.01}
{"Action":"pass","Package":"pkg/a","Elapsed":0.05}
{"Action":"run","Package":"pkg/b","Test":"TestBar"}
{"Action":"pass","Package":"pkg/b","Test":"TestBar","Elapsed":0.02}
{"Action":"pass","Package":"pkg/b","Elapsed":0.03}
`
	res, err := parseGoTestJSON(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Passed || res.TestCount != 2 || res.PackageCount != 2 {
		t.Fatalf("unexpected: %#v", res)
	}
	summary := formatGoTestSummary(res)
	if !strings.Contains(summary, "✅ PASS") || !strings.Contains(summary, "2 tests") {
		t.Fatalf("summary: %s", summary)
	}
}

func TestParseGoTestJSONFailure(t *testing.T) {
	in := `{"Action":"run","Package":"pkg/a","Test":"TestFail"}
{"Action":"output","Package":"pkg/a","Test":"TestFail","Output":"    foo_test.go:12: boom\n"}
{"Action":"fail","Package":"pkg/a","Test":"TestFail","Elapsed":0.01}
{"Action":"pass","Package":"pkg/a","Test":"TestOk","Elapsed":0.01}
{"Action":"pass","Package":"pkg/a","Elapsed":0.02}
`
	res, err := parseGoTestJSON(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed || len(res.Failures) != 1 {
		t.Fatalf("unexpected: %#v", res)
	}
	if !strings.Contains(res.Failures[0].Log, "foo_test.go:12") {
		t.Fatalf("log: %s", res.Failures[0].Log)
	}
	summary := formatGoTestSummary(res)
	if strings.Contains(summary, "TestOk") {
		t.Fatalf("should not mention passing test: %s", summary)
	}
}

func TestParseGoTestJSONDeduplicatesPackageFailAndHandlesBuildOutput(t *testing.T) {
	in := `{"Action":"run","Package":"pkg/a","Test":"TestA"}
{"Action":"output","Package":"pkg/a","Test":"TestA","Output":"    a_test.go:10: fail A\n"}
{"Action":"fail","Package":"pkg/a","Test":"TestA","Elapsed":0.01}
{"Action":"run","Package":"pkg/a","Test":"TestB"}
{"Action":"output","Package":"pkg/a","Test":"TestB","Output":"    a_test.go:20: fail B\n"}
{"Action":"fail","Package":"pkg/a","Test":"TestB","Elapsed":0.01}
{"Action":"output","Package":"pkg/a","Output":"FAIL\tpkg/a\t0.02s\n"}
{"Action":"fail","Package":"pkg/a","Elapsed":0.02}
`
	res, err := parseGoTestJSON(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Failures) != 2 {
		t.Fatalf("expected 2 deduplicated test failures (not package duplicate), got %d: %#v", len(res.Failures), res.Failures)
	}
	summary := formatGoTestSummary(res)
	if !strings.Contains(summary, "2 failed of 2 tests") {
		t.Fatalf("expected '2 failed of 2 tests', got:\n%s", summary)
	}

	buildErrJSON := `{"Action":"start","Package":"pkg/b"}
{"ImportPath":"pkg/b","Action":"build-output","Output":"# pkg/b\n"}
{"ImportPath":"pkg/b","Action":"build-output","Output":"./store.go:85:12: undefined: os\n"}
{"ImportPath":"pkg/b","Action":"build-fail"}
`
	res2, err := parseGoTestJSON(strings.NewReader(buildErrJSON))
	if err != nil {
		t.Fatal(err)
	}
	if res2.Passed {
		t.Fatalf("expected build-fail to set Passed=false")
	}
	summary2 := formatGoTestSummary(res2)
	if !strings.Contains(summary2, "undefined: os") {
		t.Fatalf("expected compiler error in build-fail summary, got:\n%s", summary2)
	}
}
