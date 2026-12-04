package model_test

import (
	"testing"

	"github.com/can3p/pcom/pkg/model"
	"github.com/stretchr/testify/require"
)

func TestUser_AvatarHue(t *testing.T) {
	t.Parallel()

	alice := &model.User{Username: "alice"}
	require.Equal(t, alice.AvatarHue(), (&model.User{Username: "alice"}).AvatarHue(), "the same for a username every time")

	seen := map[int]bool{}

	for _, name := range []string{"alice", "bob", "carol", "dave", "erin", "frank", "grace", "heidi", "", "борис"} {
		h := (&model.User{Username: name}).AvatarHue()
		require.GreaterOrEqual(t, h, 1, name)
		require.LessOrEqual(t, h, model.AvatarHues, name)

		seen[h] = true
	}

	require.Greater(t, len(seen), 1, "the hue varies between usernames")

	var nobody *model.User
	require.Equal(t, "?", nobody.AvatarInitial())
}
