package live

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/zibbp/ganymede/internal/config"
	"github.com/zibbp/ganymede/internal/database"
	"github.com/zibbp/ganymede/internal/platform"
	"github.com/zibbp/ganymede/internal/utils"
	"github.com/zibbp/ganymede/tests/pgtest"
)

// With stream reconnects on, a capture waiting for its stream to return records it in the same video,
// so the live check starts no other archive, also when the stream comes back under a new ID.
func TestShouldStartLiveArchiveLeavesResumingCapture(t *testing.T) {
	// The live check reads the config for streams without an archive
	dir := t.TempDir()
	t.Setenv("TWITCH_CLIENT_ID", "test")
	t.Setenv("TWITCH_CLIENT_SECRET", "test")
	t.Setenv("CONFIG_DIR", dir)
	t.Setenv("LOGS_DIR", dir)
	_, err := config.Init()
	require.NoError(t, err)

	ctx := t.Context()
	store := database.NewDatabase(ctx, database.DatabaseConnectionInput{DBString: pgtest.ConnectionString(t), IsWorker: true})
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	previous := reconnectEnabled
	t.Cleanup(func() { reconnectEnabled = previous })
	reconnectEnabled = func() bool { return true }

	fake := &resumeTestPlatform{live: true}
	service := &Service{Store: store, PlatformTwitch: fake}
	channel := store.Client.Channel.Create().SetName("eerie").SetExtID("23161357").SetDisplayName("eerie").SetImagePath("").SaveX(ctx)
	lwc := store.Client.Live.Create().SetChannel(channel).SetWatchLive(true).SaveX(ctx)
	lwc.Edges.Channel = channel
	video := store.Client.Vod.Create().
		SetChannel(channel).
		SetExtID("first-stream").
		SetExtStreamID("first-stream").
		SetPlatform(utils.PlatformTwitch).
		SetType(utils.Live).
		SetTitle("Test live archive").
		SetStatus(utils.ArchiveRunning).
		SetWebThumbnailPath("").
		SetVideoPath("").
		SaveX(ctx)
	queue := store.Client.Queue.Create().SetVod(video).SetLiveArchive(true).SetTaskVideoDownload(utils.Running).SaveX(ctx)

	start, err := service.shouldStartLiveArchive(ctx, lwc, platform.LiveStreamInfo{ID: "second-stream"})
	require.NoError(t, err)
	require.False(t, start, "the waiting capture takes the stream back")

	// Once the capture has ended, a stream under a new ID gets its own archive
	store.Client.Queue.UpdateOne(queue).SetTaskVideoDownload(utils.Success).ExecX(ctx)
	store.Client.Vod.UpdateOne(video).SetStatus(utils.ArchiveFinalizing).ExecX(ctx)
	start, err = service.shouldStartLiveArchive(ctx, lwc, platform.LiveStreamInfo{ID: "second-stream"})
	require.NoError(t, err)
	require.True(t, start)

	// Without reconnects, a stream under a new ID always gets its own archive
	store.Client.Queue.UpdateOne(queue).SetTaskVideoDownload(utils.Running).ExecX(ctx)
	reconnectEnabled = func() bool { return false }
	start, err = service.shouldStartLiveArchive(ctx, lwc, platform.LiveStreamInfo{ID: "third-stream"})
	require.NoError(t, err)
	require.True(t, start)
}
