# JSON Feed media provider

JSON Feed 1.1 is an optional provider in the **existing Photos application**.
It does not import an external media library or require a service-specific API.

Configure Photos → JSON Feed on the device, or **Settings → Display → JSON Feed** in the web UI:
1. Enter an absolute HTTP(S) feed URL (ordinary query parameters are opaque).
   The URL is an ordinary readable/writable text setting, including in Home Assistant
   and the Node settings API. Anyone granted access to those settings can read it.
2. Enable the provider. Existing Immich and Google Photos settings are untouched.
3. Explicitly choose **JSON Feed** or **Existing + JSON Feed** independently for
   the Photos app, wallpaper and screen saver. All three default to existing
   Immich/Google sources. Mixed mode interleaves sources without shuffling the feed.
4. Change the **Refresh feed (toggle)** switch in either direction to discard its
   small cache and restart the ranked traversal with renewed media URLs.

The same fields are exposed through the shared settings API. Home Assistant gets
source selects, enable/refresh switches, a text URL editor and a status
sensor. Long URLs (up to 4096 bytes) should be entered on-device or via the web UI;
the existing HA text transport only accepts 255 characters. Privileged Node settings
may read and write the URL and control selection/enabling/refresh.

## Feed shape

Only attachment URLs are used, never embedded bytes or HTML. Items need an ID.
The document needs the JSON Feed 1.1 version, a title and an items array.
Item order and attachment order are retained across absolute next_url pages.

```json
{
  "version": "https://jsonfeed.org/version/1.1",
  "title": "Ranked media",
  "next_url": "https://media.example.com/feed?page=2",
  "items": [
    {
      "id": "result-1",
      "attachments": [
        {"url": "https://cdn.example.com/one.jpg", "mime_type": "image/jpeg"}
      ]
    },
    {
      "id": "result-2",
      "attachments": [
        {"url": "https://cdn.example.com/two.mp4", "mime_type": "video/mp4"}
      ]
    }
  ]
}
```

Omit next_url on the last page. Relative URLs, userinfo, fragments and non-HTTP(S)
schemes are rejected. Refreshing a feed cannot renew a signed URL while its video
is already playing; return to Photos and refresh before reopening that item.

## Shared behavior and mixed media

Feed images use the same Photos frame/history, timing, fit (including slow pan),
transitions, wallpaper and screen-saver rendering as other providers.
EchoLocal automatically starts video entries in the existing video player and
advances to the next entry after natural completion. Pause keeps the current
video paused. Manual stop returns to its card without immediately restarting it;
tap **Play video** to retry explicitly or navigate to another entry. Playback
errors are skipped after a five-second delay, not reloaded every UI tick.
The shared view enables this through an optional scoped autoplay integration;
hosts that only supply the older play callback retain manual play cards.

A video-capable native screen saver opts in through Selection.AllowVideos and an
idleview autoplay callback. Images retain their interval/fit/transition behavior;
videos run silently inside the selected Photos visual slot beneath the saver clock
and wake targets. Natural EOF advances, failures skip after five seconds, and late
next batches are retried. At most one saver video decoder runs at once, even with two
Photos slots. Wake, a covering page, a source change, screen-off or quiet night mode
stops the owned playback. Saver video uses isolated playout: no foreground player
page, speaker audio, volume or now-playing session is claimed.

Choose the native saver, a Photos visual and the feed/mixed saver source. No
separate video toggle is required. Other saver implementations retain their own
behavior. Legacy still-only saver hosts and wallpaper continue to filter videos;
wallpaper cannot opt into video decoding.

Supported attachment declarations: image/jpeg, image/png, image/webp, video/mp4,
video/webm. Video container support is not a promise that every contained codec is
supported. Unsupported codecs and unavailable video links are reported by the
existing player. Refresh expired CDN URLs. Invalid/expired image links and unsupported
attachments are skipped; partial status asks the user to check MIME types and refresh.
Empty feeds have an empty status; unreachable and invalid documents have separate
actionable status. No raw feed error/URL is included in status or logs.

## Bounds and caching

A page is fetched on demand, not the entire result set: at most 2 MiB/page,
1024 items/page, 128 pages/traversal, 8192 examined attachments/traversal.
Pagination cycles stop with a partial status. At most one new page is requested per
five-second library tick, and at most 24 attachment descriptors are drawn per tick.
Image downloads have a 12 MiB cap, 15-second timeout, at most five redirects and an
8-megapixel/8192-pixel-axis decode ceiling. Images are then shrunk for the display.
A four-item prefetch window and hard 48 MiB image-cache budget per feed surface
are used with the shared cache/history code. Oversized processed images are skipped
with partial status rather than exceeding the byte budget. The shared 12-picture
navigation history is retained;
videos are streamed/ranged by the existing player, not downloaded into this cache.
The feed has a bounded cache and independent cursor for each of the app, wallpaper
and screen saver, so they cannot consume each other's ranked items. Unselected
wallpaper/saver feed sessions do not fetch. Existing provider order is not disturbed.

After a successful complete traversal, the provider reloads the feed from its
first page on the next provider tick (at most five seconds), renewing media links
and repeating the full ranked list rather than just replaying its final cache.
Unread items and pagination are never cut short. Empty or unusable feeds retry
after one minute; image-only surfaces also back off for video-only feeds.
Only a running provider resets its ephemeral cache, never a read-only control
client constructing the same components. A restart starts the feed from the first
page; private remote video URLs are not
persisted in the photo index. Manual refresh starts over immediately on the next tick.
Fetches use the application's existing certificate/routing policy.
