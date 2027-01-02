// 版权所有 (c) 2027 WorkMesh。保留所有权利。
package service

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPersonalPackageTotals(t *testing.T) {
	for _, n := range []int64{-1, 0, 100} {
		_, _, err := personalTotals("0.11", "1.00000001", n)
		require.Error(t, err)
	}
	total, credit, err := personalTotals("0.11", "1.00000001", 99)
	require.NoError(t, err)
	require.Equal(t, "10.89", total)
	require.Equal(t, "99.00000099", credit)
	total, credit, err = personalTotals("50.00", "5000.00000000", 1)
	require.NoError(t, err)
	require.Equal(t, "50.00", total)
	require.Equal(t, "5000.00000000", credit)
	for _, v := range [][2]string{{"1.001", "500"}, {"1.00", "0"}, {"1.00", "999999999999"}} {
		_, _, err = personalTotals(v[0], v[1], 2)
		require.Error(t, err)
	}
}
