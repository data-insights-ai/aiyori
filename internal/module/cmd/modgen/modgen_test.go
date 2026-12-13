// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The repository's own contract bundles, with the imports module's part.
func TestTheContractBundles(t *testing.T) {
	c, err := loadContract("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, f := range c.fragments {
		for _, op := range f.ops {
			if op.id == "createImport" {
				found = op.bodyLimit > 0 && op.stream == "upload"
			}
		}
	}
	if !found || len(c.core) == 0 {
		t.Errorf("createImport has no limit or stream, or the core no operation: %+v", c.fragments)
	}
}

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const core = `openapi: 3.1.0
servers:
  - url: /api/v1
tags: []
paths:
  /a:
    get:
      operationId: getA
components:
  schemas:
    AuditAction:
      description: What happened.
      enum: [a.done]
    PersonalDataExport:
      required: [a]
      properties:
        a: {type: string}
`

// A fragment adds its paths, the requests it sends (webhooks), audit
// actions and export fields; one that defines a name twice fails.
func TestFragmentsMergeIntoTheCore(t *testing.T) {
	root := writeTree(t, map[string]string{
		coreFile: core,
		fragmentsDir + "/b.yaml": "paths:\n  /b:\n    post:\n      operationId: postB\n      x-body-limit: 10\n" +
			"webhooks:\n  bPosted:\n    post:\n      operationId: bPosted\n" +
			"x-audit-actions:\n  b.done: a b\nx-personal-data:\n  b: {type: string}\n",
	})
	c, err := loadContract(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.write(root); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(root, publishedFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"operationId: postB", "operationId: bPosted", "[a.done, b.done]", "b.done is a b", "required: [a, b]"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("the bundle lacks %q:\n%s", want, out)
		}
	}
	twice := writeTree(t, map[string]string{coreFile: core, fragmentsDir + "/b.yaml": "paths:\n  /a:\n    get:\n      operationId: getB\n"})
	if _, err := loadContract(twice); err == nil {
		t.Error("a path defined twice bundled")
	}
	unknown := writeTree(t, map[string]string{coreFile: core, fragmentsDir + "/b.yaml": "info: {}\n"})
	if _, err := loadContract(unknown); err == nil {
		t.Error("a fragment with info bundled")
	}
}

func TestTheGeneratedBlockReplacesItsLines(t *testing.T) {
	text := "x {\n\t# begin m (make generate)\n\told\n\t# end m\n}\n"
	got, err := between(text, "m", "a\nb\n")
	if want := "x {\n\t# begin m (make generate)\n\ta\n\tb\n\t# end m\n}\n"; err != nil || got != want {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := between(text, "n", ""); err == nil {
		t.Error("a missing block was found")
	}
	if got := caddyPath("/api/v1", "/imports/{importId}/start"); got != "/api/v1/imports/*/start" {
		t.Error(got)
	}
	if got := camel("link-previews"); got != "LinkPreviews" {
		t.Error(got)
	}
}

// A fragment's endpoints outside the contract bundle under its module's
// name, with their limits, streams in any direction and the routes at the
// model's pace; a stream without a known direction fails.
func TestEndpointsBundleUnderTheirModule(t *testing.T) {
	endpoints := "x-endpoints:\n  /b:\n    post:\n      operationId: callB\n" +
		"      x-access: key\n      x-body-limit: 20\n      x-stream: {direction: both, timeout: 5m}\n" +
		"  /b/{id}:\n    post:\n      operationId: waitB\n      x-access: signed\n      x-latency-excluded: true\n"
	root := writeTree(t, map[string]string{coreFile: core, fragmentsDir + "/b.yaml": endpoints})
	c, err := loadContract(root)
	if err != nil {
		t.Fatal(err)
	}
	if e := c.fragments[0].endpoints; len(e) != 2 || e[0].bodyLimit != 20 || e[0].stream != "both" || !e[1].latencyExcluded {
		t.Errorf("endpoints %+v", e)
	}
	if err := c.write(root); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(root, publishedFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "x-endpoints:\n  b:\n    /b:\n") {
		t.Errorf("the bundle lacks b's endpoints:\n%s", out)
	}
	sideways := writeTree(t, map[string]string{coreFile: core, fragmentsDir + "/b.yaml": strings.Replace(endpoints, "both", "sideways", 1)})
	if _, err := loadContract(sideways); err == nil {
		t.Error("a stream sideways bundled")
	}
}

// An endpoint names its access; an operation, whose security decides,
// does not.
func TestEndpointsNameTheirAccess(t *testing.T) {
	for name, fragment := range map[string]string{
		"no access":        "x-endpoints:\n  /b:\n    post:\n      operationId: callB\n",
		"unknown access":   "x-endpoints:\n  /b:\n    post:\n      operationId: callB\n      x-access: anyone\n",
		"operation access": "paths:\n  /b:\n    post:\n      operationId: postB\n      x-access: key\n",
	} {
		if _, err := loadContract(writeTree(t, map[string]string{coreFile: core, fragmentsDir + "/b.yaml": fragment})); err == nil {
			t.Errorf("%s bundled", name)
		}
	}
}

// A limited route leaves only its own method out of the Caddyfile's
// default limit: a GET on the path of a limited POST keeps the default.
// An endpoint of the internal port is not behind Caddy at all.
func TestTheCaddyfileLimitsEveryMethod(t *testing.T) {
	caddy := "\t@other {\n\t\t# begin module paths (make generate)\n\t\t# end module paths\n\t}\n\t# begin module limits (make generate)\n\t# end module limits\n"
	fragment := "paths:\n  /b:\n    post:\n      operationId: postB\n      x-body-limit: 10\n    get:\n      operationId: getB\n" +
		"x-endpoints:\n  /internal/b:\n    post:\n      operationId: takeB\n      x-access: internal\n      x-body-limit: 30\n"
	root := writeTree(t, map[string]string{coreFile: core, fragmentsDir + "/b.yaml": fragment, caddyFile: caddy, rulesTemplate: "{{module-streams}}\n"})
	c, err := loadContract(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeDeploy(root, c); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(root, caddyFile))
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if !strings.Contains(text, "\t\tnot {\n\t\t\tpath /api/v1/b\n\t\t\tmethod POST\n\t\t}\n") || strings.Contains(text, "not path /api/v1/b") {
		t.Errorf("GET /api/v1/b leaves the default limit:\n%s", text)
	}
	if !strings.Contains(text, "request_body @postB {\n\t\tmax_size 10\n") || strings.Contains(text, "internal") {
		t.Errorf("the limits:\n%s", text)
	}
}

// Every operation, and every signed endpoint, gets the request limits'
// 429 before its default; every POST that can be kept gets the
// Idempotency-Key with its 409 and 422, the 410 too when x-idempotent
// names its message, and a signed endpoint only then; a fragment that
// states a 429 itself fails.
func TestEveryOperationAnswersTooManyRequests(t *testing.T) {
	op := "    post:\n      operationId: postB\n      responses:\n        \"201\": {description: made}\n        default: {description: failed}\n"
	unkept := "  /c:\n    post:\n      operationId: postC\n      x-idempotent: false\n      responses:\n        \"201\": {description: made}\n" +
		"  /d:\n    post:\n      operationId: postD\n      requestBody:\n        content:\n          application/octet-stream: {}\n" +
		"      responses:\n        \"201\": {description: made}\n"
	root := writeTree(t, map[string]string{
		coreFile: core,
		fragmentsDir + "/b.yaml": "paths:\n  /b:\n" + op + unkept +
			"x-endpoints:\n  /hooks/b:\n    post:\n      operationId: hookB\n      x-access: signed\n" +
			"      x-idempotent: id\n      responses:\n        \"201\": {description: made}\n" +
			"  /hooks/c:\n    post:\n      operationId: hookC\n      x-access: signed\n      responses:\n        \"201\": {description: made}\n",
	})
	c, err := loadContract(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.write(root); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(root, publishedFile))
	if err != nil {
		t.Fatal(err)
	}
	before := "\"429\":\n          $ref: \"#/components/responses/TooManyRequests\"\n        \"409\":"
	if got := strings.Count(string(out), `"429":`); got != 5 || !strings.Contains(string(out), before) {
		t.Errorf("%d 429s:\n%s", got, out)
	}
	if got := strings.Count(string(out), idempotencyKey); got != 2 {
		t.Errorf("%d Idempotency-Keys, want postB's and hookB's:\n%s", got, out)
	}
	if got := strings.Count(string(out), messageGone); got != 1 {
		t.Errorf("%d 410s, want hookB's alone:\n%s", got, out)
	}

	root = writeTree(t, map[string]string{
		coreFile:                 core,
		fragmentsDir + "/b.yaml": "paths:\n  /b:\n" + strings.Replace(op, "        default:", "        \"429\": {description: slow}\n        default:", 1),
	})
	if _, err := loadContract(root); err == nil || !strings.Contains(err.Error(), "states a 429") {
		t.Errorf("a fragment's own 429: %v", err)
	}
}

// A kept answer is replayed for 24 hours as it was, so a POST takes a key
// only when its answer holds no content and no secret: ids, flags, times
// and enum values; any text, a code or a link, at any depth or behind a
// reference, leaves it out.
func TestOnlyContentFreeAnswersAreKept(t *testing.T) {
	answers := map[string]bool{
		`{type: object, properties: {id: {type: string, format: uuid}, at: {type: string, format: date-time}, n: {type: integer}}}`: true,
		`{type: object, properties: {state: {type: string, enum: [queued, done]}}}`:                                                 true,
		`{$ref: "#/components/schemas/Free"}`:                                                             true,
		`{type: object, properties: {code: {type: string}}}`:                                              false,
		`{type: object, properties: {items: {type: array, items: {$ref: "#/components/schemas/Named"}}}}`: false,
		`{type: object, additionalProperties: {type: string, format: uuid}}`:                              false,
		`{type: object, properties: {id: {type: string, format: uuid}}, not: {required: [id]}}`:           false,
		`{type: object}`: false,
		`{}`:             false,
	}
	for answer, want := range answers {
		doc := "openapi: 3.1.0\ncomponents:\n  schemas:\n    Free: {type: object, properties: {id: {type: string, format: uuid}}}\n" +
			"    Named: {type: object, properties: {name: {type: string}}}\n"
		var n yaml.Node
		if err := yaml.Unmarshal([]byte(doc), &n); err != nil {
			t.Fatal(err)
		}
		var op yaml.Node
		if err := yaml.Unmarshal([]byte("responses:\n  \"201\":\n    content:\n      application/json:\n        schema: "+answer+"\n"), &op); err != nil {
			t.Fatal(err)
		}
		c := &contract{doc: n.Content[0]}
		if got := c.keyed("post", op.Content[0]); got != want {
			t.Errorf("%s: keyed %v, want %v", answer, got, want)
		}
	}
}

// A create kept by its id names a GET of the contract that reads the
// created id, answers the create's schema and takes no x-also-scopes;
// any other read fails.
func TestAReadOfACreateAnswersItsSchema(t *testing.T) {
	paths := "paths:\n  /b:\n    post:\n      operationId: createB\n      x-idempotent: get %s\n" +
		"      responses:\n        \"201\": {content: {application/json: {schema: {$ref: \"#/components/schemas/B\"}}}}\n" +
		"  /b/{bId}:\n    get:\n      operationId: getB\n%s" +
		"      responses:\n        \"200\": {content: {application/json: {schema: {$ref: \"#/components/schemas/%s\"}}}}\n" +
		"components:\n  schemas:\n    B: {type: object}\n    C: {type: object}\n"
	also := "      x-also-scopes: [b-extra:read]\n"
	for read, want := range map[[3]string]string{
		{"getB", "", "B"}: "", {"getB", "", "C"}: "which answers", {"getC", "", "B"}: "no GET", {"getB", also, "B"}: "x-also-scopes",
	} {
		root := writeTree(t, map[string]string{coreFile: core, fragmentsDir + "/b.yaml": fmt.Sprintf(paths, read[0], read[1], read[2])})
		_, err := loadContract(root)
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%v: %v, want %q", read, err, want)
		}
	}
}

// A header of a success answer may carry what its body does not, so an
// answer with one is not kept, however free its body.
func TestAnAnswerWithHeadersIsNotKept(t *testing.T) {
	var op yaml.Node
	answer := "responses:\n  \"201\":\n    headers: {Location: {schema: {type: string}}}\n" +
		"    content: {application/json: {schema: {type: object, properties: {id: {type: string, format: uuid}}}}}\n"
	if err := yaml.Unmarshal([]byte(answer), &op); err != nil {
		t.Fatal(err)
	}
	if (&contract{doc: &yaml.Node{Kind: yaml.MappingNode}}).keyed("post", op.Content[0]) {
		t.Error("an answer with a header is kept")
	}
}
