package slot

import (
	"math"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

// The info platform's lobby shows about the game (infra/onboard, docs/13
// game info) is the provider's word on its math: it must match the model.
func TestOnboardInfo(t *testing.T) {
	raw, err := os.ReadFile("../../../../infra/onboard/slotdemo.yaml")
	require.NoError(t, err)
	var spec struct {
		Games []struct {
			Code string `yaml:"code"`
			Info *struct {
				RTPBP   int   `yaml:"rtp_bp"`
				MaxWinX int64 `yaml:"max_win_x"`
			} `yaml:"info"`
		} `yaml:"games"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &spec))
	for _, g := range spec.Games {
		if g.Code != CosmicCascade.Code {
			continue
		}
		require.NotNil(t, g.Info, "info")
		require.Equal(t, int(math.Round(CosmicCascade.RTP*10000)), g.Info.RTPBP, "rtp_bp")
		require.Equal(t, CosmicCascade.MaxWinX, g.Info.MaxWinX, "max_win_x")
		return
	}
	t.Fatalf("%s is not onboarded", CosmicCascade.Code)
}
