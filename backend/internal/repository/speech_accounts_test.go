// Copyright (c) 2026 WorkMesh. 保留所有权利。
package repository

import (
	"context"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSpeechAccountRepositoryRejectsStaleVersion(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	repo := newAccountRepositoryWithSQL(client, db, nil)
	account := &service.Account{ID: 42, Name: "语音账号", Platform: "speech_volcengine", Credentials: map[string]any{"api_key": "fixture"}}
	expected := time.Date(2026, 11, 27, 1, 0, 0, 0, time.UTC)

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE "accounts" SET .* WHERE .*"id" = .*"deleted_at" IS NULL.*"platform" = .*"type" = .*"updated_at" =`).
		WithArgs(sqlmock.AnyArg(), "语音账号", []byte(`{"api_key":"fixture"}`), account.ID, account.Platform, service.AccountTypeAPIKey, expected).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT EXISTS .*"updated_at" =`).
		WithArgs(account.ID, account.Platform, service.AccountTypeAPIKey, expected).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectRollback()
	_, err = repo.UpdateSpeechAccount(context.Background(), account, expected)
	require.ErrorIs(t, err, service.ErrSpeechAccountConflict)
	require.NoError(t, mock.ExpectationsWereMet())
}
