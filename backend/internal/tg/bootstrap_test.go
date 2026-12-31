package tg

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type fakeBootstrapAPI struct {
	existingGroupID int64
	createdGroups   int
	createdTopics   []string
	topics          map[string]int
	nextTopicID     int
	createGroupErr  error
}

func (f *fakeBootstrapAPI) FindExistingGroup(_ context.Context, _ string) (int64, bool, error) {
	if f.existingGroupID > 0 {
		return f.existingGroupID, true, nil
	}
	return 0, false, nil
}

func (f *fakeBootstrapAPI) CreateForumGroup(_ context.Context, _, _ string) (int64, error) {
	if f.createGroupErr != nil {
		return 0, f.createGroupErr
	}
	f.createdGroups++
	return 90001234, nil
}

func (f *fakeBootstrapAPI) ListTopics(_ context.Context, _ int64) (map[string]int, error) {
	out := make(map[string]int, len(f.topics))
	for k, v := range f.topics {
		out[k] = v
	}
	return out, nil
}

func (f *fakeBootstrapAPI) CreateTopic(_ context.Context, _ int64, title string) (int, error) {
	f.nextTopicID++
	if f.topics == nil {
		f.topics = make(map[string]int)
	}
	f.topics[title] = f.nextTopicID
	f.createdTopics = append(f.createdTopics, title)
	return f.nextTopicID, nil
}

func TestEnsureStorageGroupCreateAndIdempotent(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	meta := NewSQLMetaStore(ndb.DB())
	api := &fakeBootstrapAPI{topics: map[string]int{}, nextTopicID: 10}

	topo1, err := EnsureStorageGroup(ctx, api, meta)
	if err != nil {
		t.Fatalf("EnsureStorageGroup first run failed: %v", err)
	}
	if api.createdGroups != 1 || len(api.createdTopics) != 6 {
		t.Fatalf("expected 1 group + 6 topics created, got groups=%d topics=%v", api.createdGroups, api.createdTopics)
	}

	// Second run MUST be 100% idempotent (0 new groups, 0 new topics).
	topo2, err := EnsureStorageGroup(ctx, api, meta)
	if err != nil {
		t.Fatalf("EnsureStorageGroup second run failed: %v", err)
	}
	if topo1 != topo2 || api.createdGroups != 1 || len(api.createdTopics) != 6 {
		t.Fatalf("bootstrap not idempotent: topo1=%+v topo2=%+v groups=%d topics=%v", topo1, topo2, api.createdGroups, api.createdTopics)
	}
}

func TestEnsureStorageGroupDiscoveryAndMissingTopic(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "discover.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	meta := NewSQLMetaStore(ndb.DB())
	api := &fakeBootstrapAPI{
		existingGroupID: 7770001,
		nextTopicID:     50,
		topics: map[string]int{
			TopicNormalName:      2,
			TopicVaultName:       3,
			TopicNormalVFSName:   4,
			TopicVaultVFSName:    5,
			TopicVaultThumbsName: 6,
		},
	}

	topo, err := EnsureStorageGroup(ctx, api, meta)
	if err != nil {
		t.Fatalf("EnsureStorageGroup discovery failed: %v", err)
	}
	if api.createdGroups != 0 || topo.ChannelID != 7770001 {
		t.Fatalf("expected reuse of group 7770001, got created=%d ch=%d", api.createdGroups, topo.ChannelID)
	}
	if len(api.createdTopics) != 1 || api.createdTopics[0] != TopicThumbsName {
		t.Fatalf("expected only #Thumbnails created, got %v", api.createdTopics)
	}
}

func TestEnsureStorageGroupChannelsTooMuch(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "err.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	api := &fakeBootstrapAPI{createGroupErr: errors.New("rpcDoRequest: rpc error code 400: CHANNELS_TOO_MUCH")}
	if _, err := EnsureStorageGroup(ctx, api, NewSQLMetaStore(ndb.DB())); !errors.Is(err, ErrChannelsTooMuch) {
		t.Fatalf("expected ErrChannelsTooMuch, got %v", err)
	}
}
