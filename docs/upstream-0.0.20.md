# EchoLocal 0.0.20 library integration

Tracks [rainu/echolocal#150](https://github.com/rainu/echolocal/issues/150).
This branch merges **5f4ce57ef49f**, the exact library selected by upstream EchoLocal
0.0.20, into the fork integration. It does not merge later upstream main.

The complete release and conflict matrix is maintained with the application in
[docs/upstream-0.0.20.md](https://github.com/rainu/echolocal/blob/issue/150-upstream-0.0.20/docs/upstream-0.0.20.md).

Upstream remains the baseline for the mix engine, Cast/media, photo cursor/details,
intercom, settings/web tiers, date APIs, updates and stability changes.
Fork behavior is adapted: Talk/alternate assistants and audio-only RTC; voice drain
telemetry; Avatar; Files/DAV/SMB and owner configuration; native/legacy media;
JSON Feed and independent consumers; video brightness; custom dates and keyboard.

Focused regressions cover the MPEG-4/RGBA native protocol collision, per-lane drain
notification, cached unaligned seeks, in-band video parameters, scoped playback,
photo/video completion and assistant feedback ownership. Upstream typed Date remains;
fork calendar patterns use additive DatePattern.

The new Traditional Chinese locale uses upstream translations plus explicit English
fallback for additive fork text. This is a declared translation-review gap.
Browser checks use synthetic services. No device rollout or hardware verification is
claimed, and neither this PR nor its application dependency is to be merged before
owner acceptance of the concrete tested candidates.

Race instrumentation was attempted but cannot execute on the build kernel: ThreadSanitizer reports an unsupported 39-bit VMA range. Standard Go tests and native UBSan/protocol tests are reported separately; this is not a successful race check.

## CI qualification

CI formatting findings are normalized without changing formatter or linter rules.
The application also reports a substantial backlog in pre-existing fork code
(e.g. unchecked fixture operations and English spell-check reports on Italian
translations). Representative Avatar/filesystem source files are byte-unchanged
from the integration baseline. Those reports are not represented as a clean CI
run, and broad unrelated cleanup is not silently folded into this release merge.
The PR records the current distinction between passing functional/build checks
and remaining lint findings for owner review.
