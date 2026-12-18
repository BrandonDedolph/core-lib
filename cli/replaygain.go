// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"fmt"

	"github.com/BrandonDedolph/core-lib/loudness"
	"github.com/BrandonDedolph/core-lib/syncer"
	"github.com/spf13/cobra"
)

func newReplayGainCmd() *cobra.Command {
	var dst string
	cmd := &cobra.Command{
		Use:   "replaygain",
		Short: "Measure the FLACs already on the iPod and write their ReplayGain tags",
		Long: `Measures every FLAC under Music/ on the iPod and writes REPLAYGAIN_TRACK_GAIN,
_TRACK_PEAK, _ALBUM_GAIN and _ALBUM_PEAK into it: EBU R128 loudness, to -14
LUFS (the level downloads are tagged to, so old and new albums play alike),
the real sample peak, and an album gain measured over the whole album.

A sync does this already for every song whose source it has, measuring the
source on this computer. This command is for the songs whose source is not
here: it reads them off the iPod, one at a time, which is slow over USB 2.
The tags are written in place, in the files' metadata padding, and each
file keeps its size and time, so a later sync does not copy it again. A file
with no padding to spare keeps the tags it has.

Measurements are cached as each album finishes, so running it again — after
an interruption, or to check — measures only what it has not measured yet.`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if dst == "" {
				return errors.New("--dst is required: the iPod's volume root (D:\\, /media/IPOD)")
			}
			stdout, stderr := cmd.OutOrStdout(), cmd.ErrOrStderr()
			var cache *loudness.Cache
			if p, err := loudnessCachePath(); err == nil {
				cache = loudness.OpenCache(p)
			}
			rep, err := syncer.TagDevice(cmd.Context(), dst, cache, func(album string, n, of int) {
				fmt.Fprintf(stdout, "  [%d/%d] %s\n", n, of, album)
			})
			fmt.Fprintf(stdout, "\n%d album(s): %d song(s) tagged, %d already right\n", rep.Albums, rep.Tagged, rep.Kept)
			printWarnings(stderr, rep.Warnings)
			return err
		},
	}
	cmd.Flags().StringVar(&dst, "dst", "", "The iPod's volume root (D:\\, /media/IPOD)")
	return cmd
}
