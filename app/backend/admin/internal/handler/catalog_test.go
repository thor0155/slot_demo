package handler

import (
	"testing"

	"github.com/gin-gonic/gin/binding"
	"github.com/stretchr/testify/assert"
)

// platform keeps a sort as an int32: one past it is refused here, not
// wrapped round.
func TestSortFitsPlatform(t *testing.T) {
	game := gameReq{Provider: "p", Name: "N", Status: "active"}
	for sort, ok := range map[int]bool{0: true, -2147483648: true, 2147483647: true, 2147483648: false, -2147483649: false} {
		game.Sort = sort
		assert.Equal(t, ok, binding.Validator.ValidateStruct(&game) == nil, "game sort %d", sort)
		notice := announcementReq{Text: "t", Sort: sort}
		assert.Equal(t, ok, binding.Validator.ValidateStruct(&notice) == nil, "announcement sort %d", sort)
	}
}
