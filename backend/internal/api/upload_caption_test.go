package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

func TestChunkMkdirTreeOpsDeep12LevelsStaysUnder950Chars(t *testing.T) {
	nodes := make([]tg.OpsFolderNode, 0, 12)
	parent := "root"
	for i := 0; i < 12; i++ {
		id := fmt.Sprintf("11111111-2222-3333-4444-%012d", i)
		name := fmt.Sprintf("L%02d_%s", i, strings.Repeat("x", 86))
		nodes = append(nodes, tg.OpsFolderNode{ID: id, ParentID: parent, Name: name})
		parent = id
	}

	const ts = int64(1700001234)
	batches := ChunkMkdirTreeOps("normal", nodes, ts, nil)
	if len(batches) < 2 {
		t.Fatalf("expected 12 deep ~90-char folders to split into multiple batches, got %d", len(batches))
	}

	var decodedAll []tg.OpsFolderNode
	for idx, b := range batches {
		enc, err := tg.EncodeOpsEvent(tg.OpsEvent{
			Op: "mkdir_tree", Drive: "normal", Tree: b, Timestamp: ts,
		}, nil)
		if err != nil {
			t.Fatalf("batch %d encode failed: %v", idx, err)
		}
		if len(enc) > maxEncodedOpsLen {
			t.Fatalf("batch %d exceeded %d chars: got %d", idx, maxEncodedOpsLen, len(enc))
		}
		got, ok, err := tg.DecodeOpsEvent(enc, nil)
		if err != nil || !ok {
			t.Fatalf("batch %d decode failed: ok=%v err=%v", idx, ok, err)
		}
		if got.Op != "mkdir_tree" {
			t.Fatalf("batch %d unexpected op %q", idx, got.Op)
		}
		decodedAll = append(decodedAll, got.Tree...)
	}

	if len(decodedAll) != len(nodes) {
		t.Fatalf("expected %d total folders after round-trip, got %d", len(nodes), len(decodedAll))
	}
	for i := range nodes {
		if decodedAll[i] != nodes[i] {
			t.Fatalf("folder %d mismatch: got %+v want %+v", i, decodedAll[i], nodes[i])
		}
	}
}
