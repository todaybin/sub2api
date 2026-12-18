// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service/speech"
	"github.com/stretchr/testify/require"
)

func TestSpeechBillingGroupScopesSmartKeyToAuthorizedPointsGroups(t *testing.T) {
	price := 0.1
	model := speech.Model{ID: "live-asr", Label: "实时转写", Kind: "asr", Provider: "volcengine", AccountID: 1,
		ResourceID: "fixture", Groups: []int64{1, 2, 3, 4, 5}, Languages: []string{"auto"}, USDPerUnit: &price,
		Unit: "seconds", Version: "v1", Enabled: true}
	blocked := &Group{ID: 1, Status: StatusActive, AllowPointsBilling: true, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"other-model"}}}
	disabled := &Group{ID: 2, Status: "inactive", AllowPointsBilling: true}
	fixed := &Group{ID: 3, Status: StatusActive, AllowPointsBilling: true}
	authorized := &Group{ID: 4, Status: StatusActive, AllowPointsBilling: true}
	secondary := &Group{ID: 5, Status: StatusActive, AllowPointsBilling: true}
	key := &APIKey{RoutingMode: "smart", Group: fixed, SmartGroups: []*Group{blocked, disabled, authorized, secondary}}
	require.Same(t, authorized, SpeechBillingGroup(key, model, 0))
	require.Same(t, secondary, SpeechBillingGroup(key, model, secondary.ID))
	require.Nil(t, SpeechBillingGroup(key, model, fixed.ID))
	require.Nil(t, SpeechBillingGroup(key, model, blocked.ID))
	require.Nil(t, SpeechBillingGroup(key, model, disabled.ID))

	key.SmartGroups = []*Group{secondary}
	require.Nil(t, SpeechBillingGroup(key, model, authorized.ID))
	key.RoutingMode = "fixed"
	require.Same(t, fixed, SpeechBillingGroup(key, model, 0))
	require.Nil(t, SpeechBillingGroup(key, model, secondary.ID))
	model.Enabled = false
	require.Nil(t, SpeechBillingGroup(key, model, 0))
}

type speechBillingStoreStub struct {
	UsageBillingBatchRepository
	SpeechStore
	SpeechReconciliationStore
}

func TestSpeechStoreResolvesProductionBillingLane(t *testing.T) {
	repo := &speechBillingStoreStub{}
	for _, billing := range []UsageBillingRepository{
		repo,
		ProvideUsageBillingRepository(NewUsageBillingLaneCombiner(repo)),
	} {
		gateway := &OpenAIGatewayService{usageBillingRepo: billing}
		store, err := gateway.SpeechStore()
		require.NoError(t, err)
		require.Same(t, repo, store)
		require.Implements(t, (*SpeechReconciliationStore)(nil), store)
	}
	gateway := &OpenAIGatewayService{usageBillingRepo: NewUsageBillingLaneCombiner(nil)}
	store, err := gateway.SpeechStore()
	require.ErrorIs(t, err, speech.ErrUnavailable)
	require.Nil(t, store)
}
