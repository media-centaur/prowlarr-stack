# Subtitles

Subtitle fetching is off by default. When it is on, the subliminal container checks `COMPLETED_DIR` every hour and saves a subtitle next to each video that is missing one in a language you chose (`Movie.mkv` → `Movie.en.srt`). Videos that already have a subtitle in that language, as a file or a track inside the video, are skipped.

**Turn it on:**

1. Run `./setup subtitles` and type the languages as short codes, such as `en,nl`.
2. Run `./subtitles` once to fetch for the videos already in `COMPLETED_DIR`.

**Turn it off:** run `./setup subtitles` and type `none`. Subtitles already saved stay where they are.

| What | Behaviour |
| --- | --- |
| New downloads | Retried every hour until a subtitle is found or the video is two weeks old, counted from when it landed in `COMPLETED_DIR`. |
| Videos older than two weeks | Not fetched by the hourly check. Run `./subtitles` to fetch for them. |
| `./subtitles` | Fetches for every video in `COMPLETED_DIR`, with no age limit. |
| `./subtitles <path>…` | Fetches only for those files or folders. Paths must be inside `COMPLETED_DIR`; a symlinked `COMPLETED_DIR` works under either name. |
| Providers | Subliminal's default providers. A provider that errors is skipped for the rest of that run and tried again on the next one. |
| OpenSubtitles.com | Searched always, but downloads need an account: set `OPENSUBTITLES_USERNAME` and `OPENSUBTITLES_PASSWORD` in `.env` and run `./setup --non-interactive`. Accounts have a daily download limit (VIP raises it); once it is reached, OpenSubtitles is skipped until the next run. |
| Where subtitles go | Next to the video, owned by the same user as the downloads. This suits a `COMPLETED_DIR` that is your library. If something moves videos out of `COMPLETED_DIR` soon after they land, their subtitles may be fetched late or not at all. |

`./check` and `./update` verify that subliminal still runs when subtitle fetching is on.
