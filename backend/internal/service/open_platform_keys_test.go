//go:build unit

// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

type openPlatformKeyRepoStub struct {
	APIKeyRepository
	key     *APIKey
	managed bool
}

func (r *openPlatformKeyRepoStub) GetByID(context.Context, int64) (*APIKey, error) { return r.key, nil }
func (r *openPlatformKeyRepoStub) IsOpenPlatformInferenceKey(context.Context, string) (bool, error) {
	return r.managed, nil
}

func TestOpenPlatformInternalKeyVisibility(t *testing.T) {
	for _, managed := range []bool{false, true} {
		repo := &openPlatformKeyRepoStub{key: &APIKey{ID: 1, Key: "opa_" + strings.Repeat("a", 64)}, managed: managed}
		svc := &APIKeyService{apiKeyRepo: repo}
		key, err := svc.GetByID(context.Background(), 1)
		require.NoError(t, err)
		require.NotNil(t, key)
		key, err = svc.GetUserVisibleByID(context.Background(), 1)
		if managed {
			require.ErrorIs(t, err, ErrAPIKeyNotFound)
			require.Nil(t, key)
		} else {
			require.NoError(t, err)
			require.NotNil(t, key)
		}
	}
}
