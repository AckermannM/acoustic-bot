# Metadata resolution for Spotify, SoundCloud and Deezer

> Research for ticket #8. Written 2026-12-06. Throwaway branch, never merged.
> Items marked **(verified live)** were checked by calling the endpoint on 2026-12-06.
> Items marked **(unverified)** could not be traced to a first-party source.
> Not legal advice: the terms sections summarise the text; they don't interpret it.

## Question

How do we turn a Spotify, SoundCloud or Deezer link (and similar ones) into Track metadata and a
matching YouTube download? What API access does each service give (auth, rate limits, terms on
metadata use)? What metadata do tracks, albums and playlists have? How do existing tools match
tracks to YouTube results and score the matches?

## Short answer

- **Spotify:** the official Web API still resolves **tracks and albums** with an app-only token
  (Client Credentials). You get title, artists, album, duration and ISRC. The catch is access:
  since 2026-02-11 a new Development Mode app needs a **Premium** owner. Playlist items are
  only readable for playlists the authorised user **owns or collaborates on**, so a public
  playlist someone pastes can't be read officially. Spotify's terms also prohibit products
  "integrated with streams or content from another service" and "facilitating stream ripping".
  The main tool in this space, spotdl, switched in 2026 to an **unofficial** non-API client by
  default.
- **Deezer:** the public REST API answers track, album, playlist and ISRC lookups **without any
  key** (verified live). It returns ISRC, duration and more. Its terms, updated 2026-10-27, are
  strict: private non-commercial use only, no local copies, no content database.
- **SoundCloud:** **don't go through YouTube.** yt-dlp extracts SoundCloud tracks, sets and
  playlists directly, without an API key. The official API now needs an **Artist Pro**
  subscription to register an app, and its terms forbid file-saving and mixing with other
  services.
- **Matching:** spotdl is the reference implementation. It searches YouTube Music by ISRC
  first, then by "artists - title", and scores results with fuzzy name and artist ratios, an
  exponential duration score, a forbidden-word penalty and a bonus for "song" results.
  LavaSrc, the Lavalink plugin used by music bots, does no scoring: ISRC search, then text
  search, then the first hit.

## 1. Spotify

### Access and auth

| Fact | Source |
|---|---|
| Since 2024-11-27, new apps can't use Related Artists, Recommendations, Audio Features/Analysis, Featured/Category playlists, preview URLs in multi-get responses, or algorithmic/editorial playlists. | [Spotify blog 2024-11-27](https://developer.spotify.com/blog/2024-11-27-changes-to-the-web-api) |
| Since 2025-05-15, Extended Quota Mode is open only to organisations; forum posts say the bar is a business entity and ≥250k MAU **(the exact criteria are unverified, from forum posts only)**. Developer Terms v10 took effect the same day. | [Spotify blog 2025-04-15](https://developer.spotify.com/blog/2025-04-15-updating-the-criteria-for-web-api-extended-access) |
| From 2026-02-11 (new apps) and 2026-03-09 (existing apps), Development Mode is "for personal projects for non-commercial use by individual developers". The app owner needs an active Premium subscription ("If the owner's Premium subscription lapses, the app will stop working"), and each app is capped at 5 authorised users. The endpoint changes for existing apps were postponed; new apps get them. | [Spotify blog 2026-02-06](https://developer.spotify.com/blog/2026-02-06-update-on-developer-access-and-platform-security), [Feb 2026 migration guide](https://developer.spotify.com/documentation/web-api/tutorials/february-2026-migration-guide) |
| Development Mode no longer has the batch endpoints (`GET /tracks`, `/albums`, `/artists`, …), so items must be fetched one ID per request. Search `limit` drops to max 10 (default 5). | Feb 2026 migration guide |
| The Track and Album objects lose `popularity`, `available_markets` and `linked_from`, and the Album object loses `label`. **The `external_ids` (ISRC) removal was reverted in March 2026**, so ISRC is still available. | Migration guide; [March 2026 changelog](https://developer.spotify.com/documentation/web-api/references/changes/march-2026) |
| Playlist tracks moved to `GET /playlists/{id}/items`: "only accessible for playlists owned by the current user or playlists the user is a collaborator of", otherwise 403. That needs user OAuth (`playlist-read-private`). | [Get Playlist Items reference](https://developer.spotify.com/documentation/web-api/reference/get-playlists-items) |
| Since 2026-07-23, a developer can have up to 25 Client IDs. Development Mode quota is counted **per developer account**, and a quota 429 carries `"reason": "QUOTA_EXCEEDED"`. | [Spotify blog 2026-07-23](https://developer.spotify.com/blog/2026-07-23-web-api-quota-updates), [July 2026 changelog](https://developer.spotify.com/documentation/web-api/references/changes/july-2026) |
| The rate limit is counted over a rolling 30-second window; the number isn't published. On 429, honour `Retry-After`. | [Rate limits](https://developer.spotify.com/documentation/web-api/concepts/rate-limits) |

For us, a self-hosted bot whose admin registers their own Development Mode app:
- **Tracks and albums** work with Client Credentials (no user login): `GET /tracks/{id}` and
  `GET /albums/{id}`, one request per ID.
- **Playlists** work only for the admin's own or collaborative playlists, through user OAuth.
  Arbitrary public or editorial playlists are out of reach through the official API.
- The admin's Premium subscription is a hard dependency. If it lapses, resolution stops.

### Metadata available (official API)
Track: `name`, `artists[]` (name, id), `album` (name, images, `release_date`), `duration_ms`,
`explicit`, `track_number`, `disc_number`, `external_ids.isrc`. Album: name, artists, images,
release date and paginated tracks; no `label` in Development Mode.

### Unofficial paths (for comparison only)
- **oEmbed** `https://open.spotify.com/oembed?url=…` returns only the title and a thumbnail, with
  no artist and no duration **(verified live)**.
- **Embed page** `open.spotify.com/embed/{track|playlist}/{id}` carries a `__NEXT_DATA__` JSON
  blob with title, artists, duration and release date, and for playlists a `trackList` of
  title, artist and duration. It has **no ISRC**. It needs no key **(verified live)**. It's
  undocumented and can break at any time. Spotify's Developer Terms §IV.2.4.a prohibit using
  "any robot, spider, site search/retrieval application, or other tool to retrieve, duplicate, or
  index any portion" of Spotify Content.
- **spotdl v4.5.0 (2026-05-16)** made `SpotipyFree`, a wrapper around the unofficial "SpotAPI",
  its default "due to Spotify API changes". The official API is now opt-in with
  `--use-official-api` for users with Premium.
  ([release notes](https://github.com/spotDL/spotify-downloader/releases/tag/v4.5.0),
  [PR #2626](https://github.com/spotDL/spotify-downloader/pull/2626))
- **LavaSrc** uses Client Credentials for `spsearch`, plus an optional `sp_dc` cookie or
  anonymous token (via a self-hosted "spotify-tokener") for generated playlists and lyrics.
  ([README](https://github.com/topi314/LavaSrc))

### Terms relevant to our use (Developer Terms v10 / Developer Policy, effective 2025-05-15)
- Policy §III.5: "Do not create any product or service which is integrated with streams or
  content from another service." ([policy](https://developer.spotify.com/policy))
- Terms §IV.2.2.c: no "facilitating 'stream ripping' or other functionalities that make it easier
  for users to capture" content. ([terms](https://developer.spotify.com/terms))
- Terms §IV.3.1.a / §IV.3.2.a: "Do not store Spotify Content indefinitely"; metadata and cover art
  may only be cached temporarily.
- Policy §II.4.2 / §II.5: metadata must link back to Spotify and "may only be used in connection
  with the underlying content".
- Policy §III.9 does allow a user to transfer **the metadata of their own playlists** to another
  service. It's the closest sanctioned use case to ours.

**Reading:** Using Spotify metadata to find and download audio from YouTube into a permanent
Library is hard to square with §III.5, §IV.2.2.c and §IV.3.1.a. Every tool in this space
(spotdl, LavaSrc) does it anyway. That decision belongs to the project, not to this research.

## 2. Deezer

| Fact | Source |
|---|---|
| `GET https://api.deezer.com/track/{id}`, `/album/{id}`, `/playlist/{id}` (and `/playlist/{id}/tracks`, paginated) and `/track/isrc:{ISRC}` all answer without a token or app ID. | **verified live** (e.g. `track/3135556`, `track/isrc:GBDUW0000059`) |
| Track fields include `title`, `title_short`, `title_version`, `isrc`, `duration` (seconds), `track_position`, `disk_number`, `release_date`, `explicit_lyrics`, `bpm`, `gain`, `available_countries`, `preview`, `artist`, `album` and `contributors`. | verified live |
| The rate limit is "50 requests / 5 seconds" per the client libraries. The official quota page (`/api/quota`) requires a login. **(unverified)** | e.g. [deezer-ts usage](https://guiepi.github.io/deezer-ts/documents/Usage.html) |
| Whether new developer apps can be registered: the `myapps` pages need a login, and community staff posts say access is not being opened to private individuals. **(unverified)** It doesn't matter for keyless public reads. | — |
| Terms (last updated 2026-10-27): III.1 "private, personal and non-commercial" use only. III.2: "shall not combine any Content with visual or audiovisual images". III.3: sound recordings only through the Deezer Widget. III.4: "not authorised to extract Content in order to make a separate database … [or] make any local copy". III.8: no AI use. III.10: no circumventing rate limits. | [developers.deezer.com/termsofuse](https://developers.deezer.com/termsofuse) |

Deezer is the **cleanest metadata source technically**: no key, ISRC on every track, full
playlists. It also makes a good **ISRC bridge**: a Spotify track ID gives an ISRC, which a
Deezer `track/isrc:` lookup can confirm. Storing its metadata in our Library conflicts with
III.4. yt-dlp has **no Deezer extractor** (not in
[supportedsites.md](https://github.com/yt-dlp/yt-dlp/blob/master/supportedsites.md)).

## 3. SoundCloud

| Fact | Source |
|---|---|
| "You need a SoundCloud Artist Pro subscription to register API applications and receive credentials." Self-serve through a CLI or the Your Apps page. | [Get an API key](https://developers.soundcloud.com/docs/api/register-app) |
| Client Credentials is for public resources (search, URL resolution) and goes through `secure.soundcloud.com/oauth/token` with HTTP Basic auth. Token requests are limited to 50 per 12 h per app and 30 per 1 h per IP, so cache tokens and refresh them. | [API guide](https://developers.soundcloud.com/docs/api/guide) (via search snippets; the limits are also referenced from the rate-limits page) |
| General limit: about 100 req/min per `client_id`. Streams: 1,500 per 24 h. Search: 3,000 per hour. Approved apps get up to 10×. | [Rate limits](https://developers.soundcloud.com/docs/api/rate-limits) |
| API Terms (effective 2024-03-30): "Your app must not include file-save functionality". No offline access. No "stream ripping, stream capture". No "playback experience which aggregates and streams User Content with content from other services". Uploader and SoundCloud must be credited. No AI use. | [Terms of use](https://developers.soundcloud.com/docs/api/terms-of-use) |
| yt-dlp has extractors `soundcloud`, `soundcloud:set`, `soundcloud:playlist`, `soundcloud:user` and `soundcloud:search` (`scsearch:`), with no key needed. These are public web-client endpoints, not the official API. | [yt-dlp supportedsites.md](https://github.com/yt-dlp/yt-dlp/blob/master/supportedsites.md) |

**Recommendation:** treat SoundCloud as a **direct yt-dlp source**, like YouTube, not as a
metadata source to match against YouTube. The audio is the exact upload, and many SoundCloud
tracks (DJ mixes, bootlegs, small artists) don't exist on YouTube at all. `yt-dlp -J` gives
title, uploader, duration and artwork. The official API isn't worth the Artist Pro cost
and is incompatible with a library that saves files.

## 4. Matching a Track to YouTube

### spotdl (MIT, v4.6.0, 2026-10-26), the reference algorithm
Source: [`providers/audio/base.py`](https://github.com/spotDL/spotify-downloader/blob/master/spotdl/providers/audio/base.py),
[`utils/matching.py`](https://github.com/spotDL/spotify-downloader/blob/master/spotdl/utils/matching.py),
[`providers/audio/ytmusic.py`](https://github.com/spotDL/spotify-downloader/blob/master/spotdl/providers/audio/ytmusic.py).

1. **ISRC first.** It searches YouTube Music (via `ytmusicapi`) for the bare ISRC. If exactly one
   "song"-type (verified) result comes back, it takes it. Otherwise it scores the ISRC results
   and accepts the best one if it scores above 80.
2. **Text search.** The query is `create_song_title(name, artists)`, i.e. "artists - title".
   It searches with `filter: songs` first, then `filter: videos`, 50 results each. A text
   result whose URL was also an ISRC hit wins immediately.
3. **Score each result** (`order_results`). `ratio` is `rapidfuzz.fuzz.ratio` on slugified
   strings.
   - It drops results that share no words with the song.
   - **Artists:** a main-artist ratio plus an all-artists ratio, averaged when there are
     several artists, then three "fixups" (channel name vs artist, artist names in the title,
     and so on).
   - **Name:** a fuzzy ratio, minus 15 for each **forbidden word** (remix, remaster, live,
     acoustic, slowed, reverb, instrumental, cover, karaoke, 8d, bass boost, …) that isn't in
     the original title.
   - **Album:** a ratio, mixed in only for verified non-ISRC results when album match ≤ 80.
   - **Time:** `100 · exp(-0.1 · |Δseconds|)`, so a 7 s difference already scores about 50.
   - **Hard rejects:** name ≤ 60, artists < 70, time < 25, or time < 50 with average < 75.
   - **Average:** (artists + name) / 2. Time is averaged in when the score is ≤ 85 for non-ISRC
     results. An explicit-flag mismatch costs 5.
4. **Accept** the best result immediately when it's a verified "song" with score ≥ 80.
   Otherwise it keeps collecting and returns the best overall. Since v4.5.0 the download
   itself goes through yt-dlp, and a JS runtime (Deno) is "strongly recommended" for yt-dlp.

### LavaSrc (Apache-2.0, 4.8.3), the music-bot approach
[`DefaultMirroringAudioTrackResolver`](https://github.com/topi314/LavaSrc/blob/main/main/src/main/java/com/github/topi314/lavasrc/mirror/DefaultMirroringAudioTrackResolver.java)
tries the providers in order: `ytsearch:"<ISRC>"`, then `ytsearch:<title> <author>`. It
returns the **first non-empty result**, with no scoring. Deezer (`dzisrc:`, `dzsearch:`) can be
configured as a direct provider, but that needs an `arl` cookie and a decryption key. That
falls outside anything we'd do.

### Cross-service link services
- **Odesli / song.link API:** a keyless call returns `401 PUBLIC_API_ACCESS_DEPRECATED`
  **(verified live)**. Its Notion page says v1-alpha.1 is deprecated and no new keys are
  being issued ([notice](https://linktree.notion.site/API-d0ebe08a5e304a55928405eb682f6741)).
  Don't depend on it.
- **MusicBrainz** (`/ws/2/isrc/{isrc}`, 1 req/s) can be used to enrich or check ISRCs. It's
  open data with a lenient licence. **(We didn't test this against our needs.)**

## 5. Suggested shape (input for design, not a decision)

```
Link ──► SourceResolver (per service) ──► TrackMetadata[]  {title, artists[], album?, durationMs, isrc?, sourceUrl, artworkUrl?}
                                             │
           direct sources (YouTube, SoundCloud, yt-dlp-supported) ─► yt-dlp download
           metadata-only sources (Spotify, Deezer, …) ─► YouTubeMatcher (ISRC → text, spotdl-style scoring)
                                                          └─ below threshold → let the user pick from the top N
```

- Resolvers: Deezer through the keyless public API; Spotify through the official API with the
  admin's own Client ID, so tracks and albums work; SoundCloud through yt-dlp directly.
- The matcher's interface is small (TrackMetadata in, ranked candidates with scores out), so
  it can be tested with recorded search fixtures.
- Store the **match score and the chosen video ID** on the Library entry, so a wrong match can
  be corrected and audited later.

## Open points worth their own ticket

1. **Terms stance.** Do we accept using Spotify and Deezer metadata to fetch YouTube audio into a
   permanent Library, given Spotify Policy §III.5, Terms §IV.2.2.c and Deezer III.4? Do we
   allow unofficial Spotify paths (embed page, SpotAPI) for public playlists? This needs an ADR.
2. **Spotify playlists.** Officially only the admin's own or collaborative playlists can be read
   (user OAuth, 5-user cap). Is that enough, or do we need the unofficial embed path, which
   loses ISRC?
3. **Source taxonomy.** The brief says audio comes "from YouTube". SoundCloud (and anything
   else yt-dlp supports) should probably be a direct source. Decide which services are
   metadata-only and which are direct.
4. **Uncertain-match UX.** What do the web UI and chat commands do when no result clears the
   threshold?
5. **yt-dlp runtime.** yt-dlp now wants a JS runtime (Deno) for some YouTube downloads (per the
   spotdl 4.5.0 notes). This feeds into brief open question #8 (keeping yt-dlp updated).
