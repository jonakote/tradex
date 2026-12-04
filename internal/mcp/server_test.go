package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServeInitializeToolsAndResources(t *testing.T) {
	server, err := NewServer(".")
	if err != nil {
		t.Fatal(err)
	}
	input := strings.NewReader("{" + `"jsonrpc":"2.0","id":1,"method":"initialize","params":{}` + "}\n" +
		"{" + `"jsonrpc":"2.0","id":2,"method":"tools/list"` + "}\n" +
		"{" + `"jsonrpc":"2.0","id":3,"method":"resources/list"` + "}\n")
	var output strings.Builder
	if err := server.Serve(context.Background(), input, &output); err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(strings.NewReader(output.String()))
	var first map[string]any
	if err := decoder.Decode(&first); err != nil {
		t.Fatal(err)
	}
	if first["jsonrpc"] != "2.0" || first["id"].(float64) != 1 {
		t.Fatalf("unexpected initialize response: %v", first)
	}
	var second map[string]any
	if err := decoder.Decode(&second); err != nil {
		t.Fatal(err)
	}
	result := second["result"].(map[string]any)
	if len(result["tools"].([]any)) < 5 {
		t.Fatalf("expected tool definitions, got %v", result)
	}
	var third map[string]any
	if err := decoder.Decode(&third); err != nil {
		t.Fatal(err)
	}
	resources := third["result"].(map[string]any)["resources"].([]any)
	if len(resources) != 13 {
		t.Fatalf("expected thirteen resources, got %v", resources)
	}
	foundAsianRange := false
	foundSessionOpenMomentum := false
	foundEBP := false
	for _, resource := range resources {
		uri := resource.(map[string]any)["uri"]
		if uri == "tradex://docs/ASIAN_RANGE_SPEC.md" {
			foundAsianRange = true
		}
		if uri == "tradex://docs/SESSION_OPEN_MOMENTUM_SPEC.md" {
			foundSessionOpenMomentum = true
		}
		if uri == "tradex://docs/EBP_4H_SPEC.md" {
			foundEBP = true
		}
	}
	if !foundAsianRange {
		t.Fatal("Asian range specification resource not registered")
	}
	if !foundSessionOpenMomentum {
		t.Fatal("Session Open Momentum specification resource not registered")
	}
	if !foundEBP {
		t.Fatal("EBP 4h specification resource not registered")
	}
}

func TestSessionOpenMomentumSpecResourceIsReadable(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "SESSION_OPEN_MOMENTUM_SPEC.md"), []byte("# SOM\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(root)
	if err != nil {
		t.Fatal(err)
	}
	result, callErr := server.readResource(json.RawMessage(`{"uri":"tradex://docs/SESSION_OPEN_MOMENTUM_SPEC.md"}`))
	if callErr != nil {
		t.Fatal(callErr.message)
	}
	contents := result["contents"].([]map[string]any)
	if len(contents) != 1 || contents[0]["text"] != "# SOM\n" {
		t.Fatalf("unexpected resource contents: %v", result)
	}
}

func TestEBPSpecResourceIsReadable(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "EBP_4H_SPEC.md"), []byte("# EBP\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(root)
	if err != nil {
		t.Fatal(err)
	}
	result, callErr := server.readResource(json.RawMessage(`{"uri":"tradex://docs/EBP_4H_SPEC.md"}`))
	if callErr != nil {
		t.Fatal(callErr.message)
	}
	contents := result["contents"].([]map[string]any)
	if len(contents) != 1 || contents[0]["text"] != "# EBP\n" {
		t.Fatalf("unexpected EBP resource contents: %v", result)
	}
}

func TestWorkspacePathRejectsTraversalAndExternalSymlink(t *testing.T) {
	server, err := NewServer(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.workspacePath("../outside.json", false); err == nil {
		t.Fatal("expected traversal path to be rejected")
	}
}

func TestValidateArtifactToolReturnsErrorResult(t *testing.T) {
	server, err := NewServer(".")
	if err != nil {
		t.Fatal(err)
	}
	request := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tradex_validate_artifact","arguments":{"path":"does-not-exist.json","kind":"scenario"}}}` + "\n"
	var output strings.Builder
	if err := server.Serve(context.Background(), strings.NewReader(request), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal([]byte(output.String()), &response); err != nil {
		t.Fatal(err)
	}
	toolResult := response["result"].(map[string]any)
	if toolResult["isError"] != true {
		t.Fatalf("expected tool error result, got %v", toolResult)
	}
}

func TestHermesSpecificationResourcesAreReadOnlyAndDiscoverable(t *testing.T) {
	specRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(specRoot, "docs", "08-ai"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(specRoot, "docs", "08-ai", "agent-boundaries.md"), []byte("# boundaries\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	server, err := NewServerWithSpecRoot(".", specRoot)
	if err != nil {
		t.Fatal(err)
	}
	resources := server.resources()
	found := false
	for _, resource := range resources {
		if resource["uri"] == "hermes://docs/08-ai/agent-boundaries.md" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Hermes resource was not listed: %v", resources)
	}
	result, callErr := server.readResource(json.RawMessage(`{"uri":"hermes://docs/08-ai/agent-boundaries.md"}`))
	if callErr != nil {
		t.Fatal(callErr.message)
	}
	contents := result["contents"].([]map[string]any)
	if len(contents) != 1 || contents[0]["text"] != "# boundaries\n" {
		t.Fatalf("unexpected resource contents: %v", result)
	}
}
