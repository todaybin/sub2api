//go:build unit

// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type openPlatformMediaReplayStub struct {
	UsageBillingRepository
	OpenPlatformVideoRepository
	command  *UsageBillingCommand
	finished string
	err      error
}

func (r *openPlatformMediaReplayStub) Apply(_ context.Context, cmd *UsageBillingCommand) (*UsageBillingApplyResult, error) {
	r.command = cmd
	return &UsageBillingApplyResult{Applied: true}, r.err
}
func (r *openPlatformMediaReplayStub) FinishOpenPlatformVideo(_ context.Context, id, state string) error {
	r.finished = id + ":" + state
	return nil
}

func TestOpenPlatformVideoReplaysPersistedCommand(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "完成结算", true: "结算失败继续保留"}[fail], func(t *testing.T) {
			repo := &openPlatformMediaReplayStub{}
			if fail {
				repo.err = errors.New("数据库暂不可用")
			}
			svc := &OpenAIGatewayService{usageBillingRepo: repo}
			cmd := &UsageBillingCommand{RequestID: "original", PointsCostUSD: 1.25, PointsPerUSD: 100}
			err := svc.settleOpenPlatformVideo(context.Background(), repo, &OpenPlatformVideoTask{ReservationID: "hold", Command: cmd})
			require.Same(t, cmd, repo.command)
			if fail {
				require.Error(t, err)
				require.Empty(t, repo.finished)
			} else {
				require.NoError(t, err)
				require.Equal(t, "hold:settled", repo.finished)
			}
		})
	}
}
