package tg

import (
	"fmt"
	"testing"
)

func TestEncodeOpsEventChunked80Folders(t *testing.T) {
	tree := make([]OpsFolderNode, 0, 80)
	for i := 0; i < 80; i++ {
		tree = append(tree, OpsFolderNode{
			ID:       fmt.Sprintf("folder-%03d-abcdef123456", i),
			ParentID: "root",
			Name:     fmt.Sprintf("Project Folder Number %03d", i),
		})
	}
	ev := OpsEvent{
		Op:    "mkdir_tree",
		Drive: "normal",
		Tree:  tree,
	}
	chunks, err := EncodeOpsEventChunked(ev, nil, 3800)
	if err != nil {
		t.Fatalf("EncodeOpsEventChunked failed: %v", err)
	}
	if len(chunks) < 2 {
		t.Fatalf("expected >= 2 chunks for 80 folders, got %d", len(chunks))
	}
	totalDecoded := 0
	for i, ch := range chunks {
		if len(ch) > 3800 {
			t.Fatalf("chunk %d exceeds 3800 chars: %d", i, len(ch))
		}
		got, ok, dErr := DecodeOpsEvent(ch, nil)
		if !ok || dErr != nil {
			t.Fatalf("chunk %d failed to decode: ok=%v err=%v", i, ok, dErr)
		}
		totalDecoded += len(got.Tree)
	}
	if totalDecoded != 80 {
		t.Fatalf("expected 80 decoded folder nodes across chunks, got %d", totalDecoded)
	}
}
