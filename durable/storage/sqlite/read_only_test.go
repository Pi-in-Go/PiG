package sqlite_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	chorddelta "github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/storage/sqlite"
	"github.com/Pi-in-Go/PiG/durable/storage/sqlite/node"
)

type dbFileSnapshot struct {
	main      []byte
	wal       []byte
	walExists bool
}

func snapshotDBFiles(t *testing.T, path string) dbFileSnapshot {
	t.Helper()
	mainBytes, err := os.ReadFile(path)
	mustDo(t, err)
	walBytes, err := os.ReadFile(path + "-wal")
	if errors.Is(err, os.ErrNotExist) {
		return dbFileSnapshot{main: mainBytes}
	}
	mustDo(t, err)
	return dbFileSnapshot{main: mainBytes, wal: walBytes, walExists: true}
}

func expectDBFilesUnchanged(t *testing.T, path string, want dbFileSnapshot) {
	t.Helper()
	got := snapshotDBFiles(t, path)
	if !bytes.Equal(got.main, want.main) {
		t.Fatalf("main database bytes changed (%d -> %d bytes)", len(want.main), len(got.main))
	}
	if got.walExists != want.walExists {
		t.Fatalf("WAL existence changed (%v -> %v)", want.walExists, got.walExists)
	}
	if got.walExists && !bytes.Equal(got.wal, want.wal) {
		t.Fatalf("WAL bytes changed (%d -> %d bytes)", len(want.wal), len(got.wal))
	}
}

func openReadOnlyDB(t *testing.T, path string, busyTimeoutMs *int) *node.NodeSqliteDatabase {
	t.Helper()
	return must(node.OpenNodeSqliteDatabase(path, node.NodeSqliteDatabaseOptions{
		Mode:          node.NodeSqliteReadOnly,
		BusyTimeoutMs: busyTimeoutMs,
	}))
}

func openReadOnlyStorage(
	t *testing.T, path string, busyTimeoutMs *int, options ...sqlite.SqliteStorageOptions,
) *sqlite.SqliteStorage {
	t.Helper()
	storage := must(sqlite.OpenReadOnly(openReadOnlyDB(t, path, busyTimeoutMs), options...))
	t.Cleanup(func() { _ = storage.Close(testContext) })
	return storage
}

func expectDatabaseClosed(t *testing.T, db sqlite.SqliteDatabase) {
	t.Helper()
	if _, err := db.Get("SELECT 1"); err == nil {
		t.Fatal("failed OpenReadOnly left the database open")
	}
}

func TestOpenReadOnlyWAL(t *testing.T) {
	writer, path := createSqliteStorage(t, node.NodeSqliteStorageOptions{
		NodeSqliteDatabaseOptions: node.NodeSqliteDatabaseOptions{WalAutoCheckpointPages: new(0)},
	})

	createRoot(t, writer)
	e1Id := mint[durable.EntryId](t, writer)
	e2Id := mint[durable.EntryId](t, writer)
	taskId := mint[durable.TaskId](t, writer)
	subId := mint[durable.SubmissionId](t, writer)
	docId := mint[durable.DocumentId](t, writer)

	e1Seq := commit(t, writer, durable.EntryWrite{
		Value: entry(e1Id, durable.ROOT_CONVERSATION_ID, map[string]any{"step": 1}),
	})
	e2Record := entry(e2Id, durable.ROOT_CONVERSATION_ID, map[string]any{"step": 2})
	e2Record.Head = &e1Id
	requestId, docKey := "req-ro-1", "member-1"
	docSeq := commit(t, writer,
		durable.EntryWrite{Value: e2Record},
		durable.TaskWrite{Value: pendingTask(taskId)},
		durable.SubmissionWrite{Value: durable.SubmissionRecord{
			Id:             subId,
			ConversationId: durable.ROOT_CONVERSATION_ID,
			RequestId:      &requestId,
			Type:           durable.SubmissionTypeInput,
			Status:         durable.SubmissionQueued,
		}},
		durable.DocumentCreateWrite{
			Record:  durable.DocumentCreate{Id: docId, Kind: "test.doc", Scope: sessionScope, Key: &docKey},
			Content: base(chorddelta.JsonObjectOf("count", 42)),
		},
	)

	// Writer stays open with wal_autocheckpoint = 0, so committed frames remain uncheckpointed in the WAL.
	before := snapshotDBFiles(t, path)
	if !before.walExists || len(before.wal) == 0 {
		t.Fatalf("expected non-empty WAL before opening read-only view, got exists=%v size=%d", before.walExists, len(before.wal))
	}

	reader := openReadOnlyStorage(t, path, nil)

	if conv := must(reader.Conversation(testContext, durable.ROOT_CONVERSATION_ID)); conv == nil || conv.Id != durable.ROOT_CONVERSATION_ID {
		t.Fatalf("Conversation(root) = %+v", conv)
	}
	if convs := must(reader.ScanConversations(testContext, durable.ConversationQuery{}, 10, nil)); len(convs.Items) != 1 || convs.Items[0].Id != durable.ROOT_CONVERSATION_ID {
		t.Fatalf("ScanConversations = %+v", convs.Items)
	}

	gotE1 := must(reader.Entry(testContext, e1Id))
	if gotE1 == nil || gotE1.Entry.Id != e1Id || gotE1.CommitSeq != e1Seq {
		t.Fatalf("Entry(e1) = %+v, want id=%d commitSeq=%d", gotE1, e1Id, e1Seq)
	}
	expectEqual(t, gotE1.Entry.Data, map[string]any{"step": 1})

	if gotE2 := must(reader.VisibleEntry(testContext, durable.ROOT_CONVERSATION_ID, e2Id)); gotE2 == nil || gotE2.Entry.Id != e2Id || gotE2.CommitSeq != docSeq {
		t.Fatalf("VisibleEntry(e2) = %+v, want id=%d commitSeq=%d", gotE2, e2Id, docSeq)
	}
	if head := must(reader.FindLatestHeadMarker(testContext, durable.ROOT_CONVERSATION_ID, nil)); head == nil || head.Id != e2Id || head.Head == nil || *head.Head != e1Id {
		t.Fatalf("FindLatestHeadMarker = %+v, want id=%d head=%d", head, e2Id, e1Id)
	}
	if entries := must(reader.ScanEntries(testContext, durable.EntryQuery{ConversationId: durable.ROOT_CONVERSATION_ID}, 10, nil)); len(entries.Items) != 2 || entries.Items[0].Id != e2Id || entries.Items[1].Id != e1Id {
		t.Fatalf("ScanEntries = %+v, want [%d, %d]", entries.Items, e2Id, e1Id)
	}

	if gotTask := must(reader.Task(testContext, taskId)); gotTask == nil || gotTask.Id != taskId || gotTask.State.Status != durable.TaskPending {
		t.Fatalf("Task = %+v", gotTask)
	}
	if tasks := must(reader.ScanTasks(testContext, durable.TaskQuery{}, 10, nil)); len(tasks.Items) != 1 || tasks.Items[0].Id != taskId {
		t.Fatalf("ScanTasks = %+v", tasks.Items)
	}

	if gotSub := must(reader.Submission(testContext, subId)); gotSub == nil || gotSub.Id != subId {
		t.Fatalf("Submission = %+v", gotSub)
	}
	if gotSub := must(reader.SubmissionByRequest(testContext, durable.ROOT_CONVERSATION_ID, requestId)); gotSub == nil || gotSub.Id != subId {
		t.Fatalf("SubmissionByRequest = %+v", gotSub)
	}
	if subs := must(reader.ScanSubmissions(testContext, durable.SubmissionQuery{}, 10, nil)); len(subs.Items) != 1 || subs.Items[0].Id != subId {
		t.Fatalf("ScanSubmissions = %+v", subs.Items)
	}

	address := durable.DocumentAddress{Kind: "test.doc", Scope: sessionScope, Key: &docKey}
	if gotDoc := must(reader.FindDocument(testContext, address, durable.CurrentPoint)); gotDoc == nil || gotDoc.Id != docId || gotDoc.CreatedAt != docSeq {
		t.Fatalf("FindDocument = %+v, want id=%d createdAt=%d", gotDoc, docId, docSeq)
	}
	storedDoc := must(reader.Document(testContext, docId, durable.CurrentPoint))
	if storedDoc == nil || storedDoc.Record.Id != docId || storedDoc.Record.CreatedAt != docSeq || storedDoc.Version != 1 {
		t.Fatalf("Document = %+v", storedDoc)
	}
	expectEqual(t, storedDoc.Value, chorddelta.JsonObjectOf("count", 42))
	if docs := must(reader.ScanDocuments(testContext, durable.DocumentQuery{Scope: sessionScope, At: durable.CurrentPoint}, 10, nil)); len(docs.Items) != 1 || docs.Items[0].Id != docId {
		t.Fatalf("ScanDocuments = %+v", docs.Items)
	}

	expectDBFilesUnchanged(t, path, before)

	// Closing the read-only view while the writer stays open must not checkpoint or alter main DB/WAL bytes.
	mustDo(t, reader.Close(testContext))
	expectDBFilesUnchanged(t, path, before)

	// Subsequent reads on an open read-only view observe newly committed writes and never take a writer reservation.
	liveReader := openReadOnlyStorage(t, path, new(0))
	e3Id := mint[durable.EntryId](t, writer)
	e3Seq := commit(t, writer, durable.EntryWrite{
		Value: entry(e3Id, durable.ROOT_CONVERSATION_ID, map[string]any{"step": 3}),
	})
	if gotE3 := must(liveReader.Entry(testContext, e3Id)); gotE3 == nil || gotE3.Entry.Id != e3Id || gotE3.CommitSeq != e3Seq {
		t.Fatalf("Entry(e3) after writer commit = %+v, want id=%d commitSeq=%d", gotE3, e3Id, e3Seq)
	}
	if updated := must(liveReader.ScanEntries(testContext, durable.EntryQuery{ConversationId: durable.ROOT_CONVERSATION_ID}, 10, nil)); len(updated.Items) != 3 || updated.Items[0].Id != e3Id {
		t.Fatalf("ScanEntries after writer commit = %+v, want newest id=%d", updated.Items, e3Id)
	}

	// Hold a real SQLite writer reservation (BEGIN IMMEDIATE) on a separate connection; both existing reads and a fresh
	// OpenReadOnly with zero busy timeout must succeed without contending for the writer lock.
	holder := must(node.NewDatabaseSync(path, node.DatabaseSyncOptions{TimeoutMs: 0}))
	t.Cleanup(func() {
		_ = holder.Exec("ROLLBACK")
		_ = holder.Close()
	})
	mustDo(t, holder.Exec("BEGIN IMMEDIATE"))

	if got := must(liveReader.Entry(testContext, e3Id)); got == nil || got.CommitSeq != e3Seq {
		t.Fatalf("liveReader.Entry under writer reservation = %+v", got)
	}
	contendedReader := openReadOnlyStorage(t, path, new(0))
	if got := must(contendedReader.Entry(testContext, e3Id)); got == nil || got.Entry.Id != e3Id || got.CommitSeq != e3Seq {
		t.Fatalf("contendedReader.Entry = %+v, want id=%d commitSeq=%d", got, e3Id, e3Seq)
	}
	mustDo(t, contendedReader.Close(testContext))
}

func TestOpenReadOnlyRequiresCurrentSchema(t *testing.T) {
	current := sqlite.CurrentSqliteSchemaVersion
	future := current + 1

	cases := []struct {
		name    string
		setup   func(t *testing.T, db *node.NodeSqliteDatabase)
		options []sqlite.SqliteStorageOptions
		wantErr string
	}{
		{
			name:    "empty database",
			wantErr: "no such table: durable_schema",
		},
		{
			name: "missing durable schema table",
			setup: func(t *testing.T, db *node.NodeSqliteDatabase) {
				mustDo(t, db.Exec("CREATE TABLE unrelated (id INTEGER PRIMARY KEY) STRICT"))
			},
			wantErr: "no such table: durable_schema",
		},
		{
			name: "missing schema version row",
			setup: func(t *testing.T, db *node.NodeSqliteDatabase) {
				mustDo(t, sqlite.ApplySqliteMigrations(db, nil))
				mustDo(t, db.Run("DELETE FROM durable_schema WHERE singleton = 1"))
			},
			wantErr: "SQLite schema metadata is missing",
		},
		{
			name: "missing metadata row",
			setup: func(t *testing.T, db *node.NodeSqliteDatabase) {
				mustDo(t, sqlite.ApplySqliteMigrations(db, nil))
				mustDo(t, db.Run("DELETE FROM durable_metadata WHERE singleton = 1"))
			},
			wantErr: "Durable SQLite metadata is missing",
		},
		{
			name: "older schema version",
			setup: func(t *testing.T, db *node.NodeSqliteDatabase) {
				mustDo(t, sqlite.ApplySqliteMigrations(db, sqlite.SqliteMigrations[:1]))
			},
			wantErr: fmt.Sprintf("schema version 1 is older than current version %d; migration required", current),
		},
		{
			name: "future schema version",
			setup: func(t *testing.T, db *node.NodeSqliteDatabase) {
				mustDo(t, sqlite.ApplySqliteMigrations(db, nil))
				mustDo(t, db.Run("UPDATE durable_schema SET version = ? WHERE singleton = 1", future))
			},
			wantErr: fmt.Sprintf("schema version %d is newer than current version %d", future, current),
		},
		{
			name: "invalid prefix",
			setup: func(t *testing.T, db *node.NodeSqliteDatabase) {
				mustDo(t, sqlite.ApplySqliteMigrations(db, nil))
			},
			options: []sqlite.SqliteStorageOptions{{Prefix: new("bad-prefix")}},
			wantErr: "Invalid SQLite schema prefix",
		},
	}

	for _, journal := range []string{"WAL", "DELETE"} {
		for _, tc := range cases {
			t.Run(journal+"/"+tc.name, func(t *testing.T) {
				path := databasePath(t)
				db := openDatabase(t, path)
				mustDo(t, db.Exec("PRAGMA journal_mode = "+journal))
				if tc.setup != nil {
					tc.setup(t, db)
				}
				mustDo(t, db.Close())

				original := snapshotDBFiles(t, path)
				ro := openReadOnlyDB(t, path, nil)
				// SQLite's first SELECT on a checkpointed WAL database can create an empty WAL and shared-memory index, even in mode=ro.
				// Establish the raw connection's state before handing it to Durable. A rollback-journal database needs neither file.
				if journal == "WAL" {
					if _, err := ro.Get("SELECT count(*) FROM sqlite_schema"); err != nil {
						t.Fatal(err)
					}
				}
				before := snapshotDBFiles(t, path)
				if !bytes.Equal(before.main, original.main) || !bytes.Equal(before.wal, original.wal) || (journal == "DELETE" && before.walExists) {
					t.Fatal("read-only SQLite connection changed stored bytes or created a WAL in rollback mode")
				}
				_, err := sqlite.OpenReadOnly(ro, tc.options...)
				expectError(t, err, tc.wantErr)
				expectDatabaseClosed(t, ro)
				expectDBFilesUnchanged(t, path, before)
			})
		}
	}
}

func TestOpenReadOnlyPrefixIsolation(t *testing.T) {
	path := databasePath(t)
	openPrefixedWriter := func(prefix string) *sqlite.SqliteStorage {
		storage := must(node.OpenNodeSqliteStorage(path, node.NodeSqliteStorageOptions{
			NodeSqliteDatabaseOptions: node.NodeSqliteDatabaseOptions{WalAutoCheckpointPages: new(0)},
			Prefix:                    &prefix,
		}))
		t.Cleanup(func() { _ = storage.Close(testContext) })
		return storage
	}

	alpha := openPrefixedWriter("alpha_")
	beta := openPrefixedWriter("beta_")

	createRoot(t, alpha)
	alphaId := mint[durable.EntryId](t, alpha)
	alphaSeq := commit(t, alpha, durable.EntryWrite{
		Value: entry(alphaId, durable.ROOT_CONVERSATION_ID, map[string]any{"store": "alpha"}),
	})

	createRoot(t, beta)
	betaFirstId := mint[durable.EntryId](t, beta)
	betaSecondId := mint[durable.EntryId](t, beta)
	betaSeq := commit(t, beta,
		durable.EntryWrite{Value: entry(betaFirstId, durable.ROOT_CONVERSATION_ID, map[string]any{"store": "beta", "n": 1})},
		durable.EntryWrite{Value: entry(betaSecondId, durable.ROOT_CONVERSATION_ID, map[string]any{"store": "beta", "n": 2})},
	)

	before := snapshotDBFiles(t, path)

	alphaReader := openReadOnlyStorage(t, path, nil, sqlite.SqliteStorageOptions{Prefix: new("alpha_")})
	alphaGot := must(alphaReader.Entry(testContext, alphaId))
	if alphaGot == nil || alphaGot.CommitSeq != alphaSeq {
		t.Fatalf("alpha Entry = %+v, want commitSeq=%d", alphaGot, alphaSeq)
	}
	expectEqual(t, alphaGot.Entry.Data, map[string]any{"store": "alpha"})
	if scan := must(alphaReader.ScanEntries(testContext, durable.EntryQuery{ConversationId: durable.ROOT_CONVERSATION_ID}, 10, nil)); len(scan.Items) != 1 || scan.Items[0].Id != alphaId {
		t.Fatalf("alpha ScanEntries = %+v", scan.Items)
	}

	betaReader := openReadOnlyStorage(t, path, nil, sqlite.SqliteStorageOptions{Prefix: new("beta_")})
	betaGot := must(betaReader.Entry(testContext, betaSecondId))
	if betaGot == nil || betaGot.CommitSeq != betaSeq {
		t.Fatalf("beta Entry = %+v, want commitSeq=%d", betaGot, betaSeq)
	}
	expectEqual(t, betaGot.Entry.Data, map[string]any{"store": "beta", "n": 2})
	if scan := must(betaReader.ScanEntries(testContext, durable.EntryQuery{ConversationId: durable.ROOT_CONVERSATION_ID}, 10, nil)); len(scan.Items) != 2 || scan.Items[0].Id != betaSecondId || scan.Items[1].Id != betaFirstId {
		t.Fatalf("beta ScanEntries = %+v", scan.Items)
	}

	for _, missingPrefix := range []*string{nil, new("gamma_")} {
		ro := openReadOnlyDB(t, path, nil)
		_, err := sqlite.OpenReadOnly(ro, sqlite.SqliteStorageOptions{Prefix: missingPrefix})
		expectError(t, err, "no such table")
		expectDatabaseClosed(t, ro)
	}
	expectDBFilesUnchanged(t, path, before)
}

func TestOpenReadOnlyRejectsMutationsAndClosePrecedence(t *testing.T) {
	writer, path := createSqliteStorage(t, node.NodeSqliteStorageOptions{
		NodeSqliteDatabaseOptions: node.NodeSqliteDatabaseOptions{WalAutoCheckpointPages: new(0)},
	})
	createRoot(t, writer)
	before := snapshotDBFiles(t, path)

	reader := openReadOnlyStorage(t, path, nil)
	batches := [][]durable.StorageWrite{{
		durable.EntryWrite{Value: entry(durable.IdFromNumber[durable.EntryId](10), durable.ROOT_CONVERSATION_ID, map[string]any{"x": 1})},
	}}

	assertCommitRejected := func(label string, input [][]durable.StorageWrite, wantErr string) {
		t.Helper()
		callbackInvoked := false
		_, err := reader.Commit(testContext, input, func(int, durable.Seq) { callbackInvoked = true })
		expectError(t, err, wantErr)
		if callbackInvoked {
			t.Fatalf("%s invoked receive callback", label)
		}
		if wantErr == "SqliteStorage is closed" && strings.Contains(err.Error(), "read-only") {
			t.Fatalf("%s error %q should not report read-only", label, err)
		}
	}

	assertCommitRejected("read-only Commit", batches, "SqliteStorage is read-only")
	assertCommitRejected("read-only empty Commit", nil, "SqliteStorage is read-only")
	_, err := reader.MintId()
	expectError(t, err, "SqliteStorage is read-only")
	expectDBFilesUnchanged(t, path, before)

	mustDo(t, reader.Close(testContext))
	mustDo(t, reader.Close(testContext))

	// Closed takes precedence over read-only on both Commit and MintId, as well as reads.
	assertCommitRejected("closed Commit", batches, "SqliteStorage is closed")
	_, err = reader.MintId()
	expectError(t, err, "SqliteStorage is closed")
	if strings.Contains(err.Error(), "read-only") {
		t.Fatalf("closed MintId error %q should not report read-only", err)
	}
	_, err = reader.Conversation(testContext, durable.ROOT_CONVERSATION_ID)
	expectError(t, err, "SqliteStorage is closed")
	expectDBFilesUnchanged(t, path, before)
}
