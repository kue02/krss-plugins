package readerapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

type memStore struct {
	mu   sync.Mutex
	data map[string]string
	puts int
}

func newMemStore() *memStore {
	return &memStore{data: map[string]string{}}
}

func (s *memStore) Get(_ context.Context, collection, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.data[collection+"/"+key]
	return v, ok, nil
}

func (s *memStore) Put(_ context.Context, collection, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[collection+"/"+key] = value
	s.puts++
	return nil
}

func (s *memStore) setConfig(cfg Config) {
	raw, _ := json.Marshal(cfg)
	s.data[collectionConfig+"/"+keyConfig] = string(raw)
}

type fakeHost struct {
	mu        sync.Mutex
	feeds     []plugin.HostFeed
	folders   []plugin.HostFolder
	entries   []plugin.HostEntry
	nextID    int64
	failErr   error
	queries   []plugin.HostEntriesQuery
	stateOps  []plugin.HostEntryStateUpdate
	markOps   []plugin.HostMarkAllReadRequest
	createOps []plugin.HostFeedInput
	updateOps []feedUpdateOp
	deleteOps []string
	folderOps []plugin.HostFolderInput
	renameOps []folderUpdateOp
}

// store operation wrappers are named separately to keep test assertions readable.
type feedUpdateOp struct {
	id  string
	upd plugin.HostFeedUpdate
}

type folderUpdateOp struct {
	id  string
	upd plugin.HostFolderUpdate
}

func newFakeHost() *fakeHost {
	return &fakeHost{nextID: 1000}
}

func (h *fakeHost) HostFeeds(context.Context) ([]plugin.HostFeed, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failErr != nil {
		return nil, h.failErr
	}
	return append([]plugin.HostFeed(nil), h.feeds...), nil
}

func (h *fakeHost) HostFolders(context.Context) ([]plugin.HostFolder, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failErr != nil {
		return nil, h.failErr
	}
	return append([]plugin.HostFolder(nil), h.folders...), nil
}

func (h *fakeHost) folderSubtreeIDs(id string) map[string]bool {
	children := map[string][]string{}
	exists := map[string]bool{}
	for _, f := range h.folders {
		exists[f.ID] = true
		if f.ParentID != "" {
			children[f.ParentID] = append(children[f.ParentID], f.ID)
		}
	}
	if !exists[id] {
		return map[string]bool{}
	}
	out := map[string]bool{id: true}
	queue := []string{id}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, child := range children[cur] {
			if out[child] {
				continue
			}
			out[child] = true
			queue = append(queue, child)
		}
	}
	return out
}

func (h *fakeHost) HostEntriesPage(_ context.Context, q plugin.HostEntriesQuery) (plugin.HostEntriesResponse, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.queries = append(h.queries, q)
	if h.failErr != nil {
		return plugin.HostEntriesResponse{}, h.failErr
	}
	if q.Limit > 100 {
		return plugin.HostEntriesResponse{}, errors.New("host limit exceeds 100")
	}
	if len(q.EntryIDs) > 0 {
		if len(q.EntryIDs) > 100 {
			return plugin.HostEntriesResponse{}, errors.New("too many entry ids")
		}
		byID := map[string]plugin.HostEntry{}
		for _, entry := range h.entries {
			byID[entry.ID] = entry
		}
		out := make([]plugin.HostEntry, 0, len(q.EntryIDs))
		for _, id := range q.EntryIDs {
			if entry, ok := byID[id]; ok {
				out = append(out, entry)
			}
		}
		return plugin.HostEntriesResponse{Entries: out, Total: len(out)}, nil
	}
	if q.Keyword != "" && !q.All && len(q.FeedIDs) != 1 {
		return plugin.HostEntriesResponse{}, errors.New("keyword requires All or single feed")
	}
	var folderSet map[string]bool
	if q.FolderID != "" {
		folderSet = h.folderSubtreeIDs(q.FolderID)
	}
	feedSet := map[string]bool{}
	for _, id := range q.FeedIDs {
		feedSet[id] = true
	}
	var beforeT, afterT time.Time
	if q.Before != "" {
		beforeT = parseTimeField(q.Before)
	}
	if q.After != "" {
		afterT = parseTimeField(q.After)
	}
	beforeID := int64(0)
	afterID := int64(0)
	if q.BeforeID != "" {
		beforeID, _ = strconv.ParseInt(q.BeforeID, 10, 64)
	}
	if q.AfterID != "" {
		afterID, _ = strconv.ParseInt(q.AfterID, 10, 64)
	}
	kw := strings.ToLower(strings.TrimSpace(q.Keyword))
	var matched []plugin.HostEntry
	for _, entry := range h.entries {
		if len(feedSet) > 0 && !feedSet[entry.FeedID] {
			continue
		}
		if folderSet != nil {
			if !folderSet[h.feedFolderID(entry.FeedID)] {
				continue
			}
		}
		if q.UnreadOnly != nil && entry.Read == *q.UnreadOnly {
			continue
		}
		if q.StarredOnly && !entry.Starred {
			continue
		}
		if kw != "" {
			hay := strings.ToLower(entry.Title + " " + entry.Summary + " " + entry.Content + " " + entry.Author + " " + entry.URL)
			if !strings.Contains(hay, kw) {
				continue
			}
		}
		if !beforeT.IsZero() {
			pub := entryPublished(entry)
			if !pub.Before(beforeT) {
				continue
			}
		}
		if !afterT.IsZero() {
			pub := entryPublished(entry)
			if !pub.After(afterT) {
				continue
			}
		}
		idNum, _ := strconv.ParseInt(entry.ID, 10, 64)
		if beforeID > 0 && idNum >= beforeID {
			continue
		}
		if afterID > 0 && idNum <= afterID {
			continue
		}
		matched = append(matched, entry)
	}
	sort.SliceStable(matched, func(i, j int) bool {
		switch q.Sort {
		case "id_asc":
			a, _ := strconv.ParseInt(matched[i].ID, 10, 64)
			b, _ := strconv.ParseInt(matched[j].ID, 10, 64)
			return a < b
		case "id_desc":
			a, _ := strconv.ParseInt(matched[i].ID, 10, 64)
			b, _ := strconv.ParseInt(matched[j].ID, 10, 64)
			return a > b
		default:
			pa, pb := entryPublished(matched[i]), entryPublished(matched[j])
			if !pa.Equal(pb) {
				return pa.After(pb)
			}
			a, _ := strconv.ParseInt(matched[i].ID, 10, 64)
			b, _ := strconv.ParseInt(matched[j].ID, 10, 64)
			return a > b
		}
	})
	total := len(matched)
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	end := total
	if q.Limit > 0 && offset+q.Limit < end {
		end = offset + q.Limit
	}
	out := append([]plugin.HostEntry(nil), matched[offset:end]...)
	return plugin.HostEntriesResponse{Entries: out, Total: total}, nil
}

func (h *fakeHost) feedFolderID(feedID string) string {
	for _, f := range h.feeds {
		if f.ID == feedID {
			return f.FolderID
		}
	}
	return ""
}

func (h *fakeHost) HostStats(context.Context) (plugin.HostStats, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failErr != nil {
		return plugin.HostStats{}, h.failErr
	}
	stats := plugin.HostStats{
		FeedUnread:   map[string]int{},
		FolderUnread: map[string]int{},
	}
	unreadByFeed := map[string]int{}
	for _, entry := range h.entries {
		if entry.Starred {
			stats.Starred++
		}
		if !entry.Read {
			stats.TotalUnread++
			unreadByFeed[entry.FeedID]++
		}
	}
	for _, feed := range h.feeds {
		stats.FeedUnread[feed.ID] = unreadByFeed[feed.ID]
	}
	for _, folder := range h.folders {
		sub := h.folderSubtreeIDs(folder.ID)
		total := 0
		for _, feed := range h.feeds {
			if sub[feed.FolderID] {
				total += unreadByFeed[feed.ID]
			}
		}
		stats.FolderUnread[folder.ID] = total
	}
	return stats, nil
}

func (h *fakeHost) HostEntryIDs(_ context.Context, q plugin.HostEntryIDsQuery) ([]string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failErr != nil {
		return nil, h.failErr
	}
	var out []string
	for _, entry := range h.entries {
		if q.UnreadOnly != nil && entry.Read == *q.UnreadOnly {
			continue
		}
		if q.StarredOnly && !entry.Starred {
			continue
		}
		out = append(out, entry.ID)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, _ := strconv.ParseInt(out[i], 10, 64)
		b, _ := strconv.ParseInt(out[j], 10, 64)
		return a < b
	})
	return out, nil
}

func (h *fakeHost) UpdateEntriesState(_ context.Context, in plugin.HostEntryStateUpdate) (plugin.HostEntryStateResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stateOps = append(h.stateOps, in)
	if h.failErr != nil {
		return plugin.HostEntryStateResult{}, h.failErr
	}
	idSet := map[string]bool{}
	for _, id := range in.IDs {
		idSet[id] = true
	}
	for i := range h.entries {
		if !idSet[h.entries[i].ID] {
			continue
		}
		if in.Read != nil {
			h.entries[i].Read = *in.Read
		}
		if in.Starred != nil {
			h.entries[i].Starred = *in.Starred
		}
	}
	return plugin.HostEntryStateResult{Updated: len(idSet)}, nil
}

func (h *fakeHost) MarkAllRead(_ context.Context, in plugin.HostMarkAllReadRequest) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.markOps = append(h.markOps, in)
	if h.failErr != nil {
		return h.failErr
	}
	folderSet := map[string]bool{}
	if in.FolderID != "" {
		folderSet = h.folderSubtreeIDs(in.FolderID)
	}
	var beforeT time.Time
	if in.Before != "" {
		beforeT = parseTimeField(in.Before)
	}
	for i := range h.entries {
		if in.FeedID != "" && h.entries[i].FeedID != in.FeedID {
			continue
		}
		if in.FolderID != "" && !folderSet[h.feedFolderID(h.entries[i].FeedID)] {
			continue
		}
		if !beforeT.IsZero() && !entryPublished(h.entries[i]).Before(beforeT) {
			continue
		}
		h.entries[i].Read = true
	}
	return nil
}

func (h *fakeHost) CreateFeed(_ context.Context, in plugin.HostFeedInput) (plugin.HostFeed, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.createOps = append(h.createOps, in)
	if h.failErr != nil {
		return plugin.HostFeed{}, h.failErr
	}
	for _, f := range h.feeds {
		if f.URL == in.URL {
			return plugin.HostFeed{}, fmt.Errorf("duplicate feed url: %s", in.URL)
		}
	}
	h.nextID++
	feed := plugin.HostFeed{ID: strconv.FormatInt(h.nextID, 10), Title: in.Title, URL: in.URL, FolderID: in.FolderID}
	if feed.Title == "" {
		feed.Title = in.URL
	}
	h.feeds = append(h.feeds, feed)
	return feed, nil
}

func (h *fakeHost) UpdateFeed(_ context.Context, id string, in plugin.HostFeedUpdate) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.updateOps = append(h.updateOps, feedUpdateOp{id: id, upd: in})
	if h.failErr != nil {
		return h.failErr
	}
	for i := range h.feeds {
		if h.feeds[i].ID != id {
			continue
		}
		if in.Title != nil {
			h.feeds[i].Title = *in.Title
		}
		if in.FolderID != nil {
			h.feeds[i].FolderID = *in.FolderID
		}
		if in.URL != nil {
			h.feeds[i].URL = *in.URL
		}
		return nil
	}
	return errors.New("feed not found")
}

func (h *fakeHost) DeleteFeed(_ context.Context, id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.deleteOps = append(h.deleteOps, id)
	if h.failErr != nil {
		return h.failErr
	}
	for i := range h.feeds {
		if h.feeds[i].ID == id {
			h.feeds = append(h.feeds[:i], h.feeds[i+1:]...)
			return nil
		}
	}
	return nil
}

func (h *fakeHost) CreateFolder(_ context.Context, in plugin.HostFolderInput) (plugin.HostFolder, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.folderOps = append(h.folderOps, in)
	if h.failErr != nil {
		return plugin.HostFolder{}, h.failErr
	}
	h.nextID++
	folder := plugin.HostFolder{ID: strconv.FormatInt(h.nextID, 10), Name: in.Name, ParentID: in.ParentID}
	h.folders = append(h.folders, folder)
	return folder, nil
}

func (h *fakeHost) UpdateFolder(_ context.Context, id string, in plugin.HostFolderUpdate) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.renameOps = append(h.renameOps, folderUpdateOp{id: id, upd: in})
	if h.failErr != nil {
		return h.failErr
	}
	for i := range h.folders {
		if h.folders[i].ID != id {
			continue
		}
		if in.Name != nil {
			h.folders[i].Name = *in.Name
		}
		if in.ParentID != nil {
			h.folders[i].ParentID = *in.ParentID
		}
		return nil
	}
	return errors.New("folder not found")
}
