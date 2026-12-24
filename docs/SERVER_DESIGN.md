# NAVTEX server and web client: design

Status: proposal for review. Companion documents: `docs/YAND_UI.md` (what YaND does, from screenshots and the manual),
`docs/DESIGN.md` (decoder), `docs/DEVIATIONS.md`.

## 1. Goals and non-goals
Goal: everything YaND does that the developer uses, as a server (decoder + database) with a browser client, usable from any device on the
network, with several clients at once. Settings can be changed only from the local network.

Not now: DX-A report format, DX-Atlas interface, sound-card sample-rate calibration (our timing is data-driven), a native/local
GUI, I/Q input in the UI (the decoder still supports it from files).

## 2. Architecture
One new executable, `navtexd` (the existing `navtex` command stays as the batch/console tool). Pure Go, no cgo, Windows and Linux.

```
audio source (VAC/sound card/stdin/file)
        |
   channel engine  ---- meters, spectrum, scope, LEDs ---->  event bus  ---->  WebSocket clients
   (DDC, FSK receiver, SITOR, segmenter)                        |
        | text lines, messages                                  +--> store writer (file store)
        v                                                       +--> system log
   identification + autocorrection ---> store <--- REST API <--- browser client (static files embedded in the binary)
```
Packages (new unless noted): `internal/engine` (wraps `pipeline`; live meters and control), `internal/store` (the message log in one SQLite database, see section 43; the system log and quality history are plain files), `internal/stations` (done: YaND station file), `internal/ident` (station identification),
`internal/autocorr` (word reconstruction), `internal/ephem` (sun position), `internal/report` (NavtexDX text),
`internal/api` (HTTP, WebSocket, roles), `internal/settings` (config tree, persisted as JSON; extends `internal/config`),
`web/` (the client; embedded with `go:embed`, no build step: ES modules, canvas charts).

A server can run several *channels* (e.g. 518 and 490 from two audio inputs); each channel has its own source, frequency and
decoder; all records carry the channel frequency. The first milestone runs one channel; the schema and API are keyed by channel.

## 3. Roles and security
- Two roles chosen from the connecting socket's **direct** peer address: `admin` for loopback and private networks
  (10/8, 172.16/12, 192.168/16, 169.254/16, fc00::/7, ::1; extendable with `server.admin_networks`, e.g. a VPN range),
  `viewer` for everything else. Forwarding headers are ignored.
- Viewers can watch: live text, status, meters, spectrum, messages, schedule, statistics. They cannot change anything, and
  they never receive the operator's coordinates (distance and bearing are shown, position is not).
- State-changing requests also require a matching `Origin`/`Host` (defends against a web page attacking a LAN server). The access
  token (`server.token`) is not asked of clients on the local network (since December 2026; before, a token set for remote
  administration was also required locally, and a browser that saved one locked itself out). A proxy that forwards without
  any forwarding header makes every client look local: such a setup needs the tunnel listener (`server.tunnel_listen`) or
  `server.public_hosts`.
- Viewers from outside the local network can be given full access with the access token: `server.remote_admin` (off by default;
  needs a token of at least 16 characters, which Options can generate). A viewer then sees a "Log in" link; the login sets a
  30-day cookie (`HttpOnly`, `SameSite=Strict`, `Secure` when the page came in over https, seen from `X-Forwarded-Proto` or
  `Cf-Visitor`), or the token may be sent in an `X-Navtex-Token` header. Such a session ("admin (remote)", with a Log out link)
  has full access, the same as the local network (since December 2026; before, it could not change `server.*` settings,
  folders, file names or radio addresses). It is still not sent the token's value; when it changes the token, the response
  gives that browser the new token as its cookie, so it keeps its access. Wrong tokens, from the
  login box, a header or a cookie, are counted (`loginlimit.go`): 5 per client in 10 minutes lock that client out for 15 minutes,
  40 in total lock every remote client out; the same wrong token twice in a row counts once, so a stale cookie after a token
  change cannot lock its owner out. Clients on the local network are never limited.
- Viewers are also limited in what they may use up (`viewerlimit.go`): `server.max_viewers` (50) and `server.max_per_viewer`
  (6) live connections, and `server.viewer_rate` (10) requests per second with a burst of 6 seconds' worth (searches and
  reports cost 5). The client address is the one Cloudflare reports (`Cf-Connecting-Ip`), else the peer address.
- Listens on `127.0.0.1` by default; `server.listen` opens it to the LAN. No TLS in the server; use a VPN or reverse proxy for
  remote viewing.
- Concurrent edits: every editable record carries a version; a stale update is refused and the client reloads (last-writer
  conflicts are rare with one operator).

## 4. Engine additions (what the decoder must provide)
Existing: text events with send time, lock/unlock, bit order, carrier found/track, messages. New, all streamed:
| Item | Source |
|---|---|
| Input level, clipping flag | peak/RMS of input blocks, ~10/s |
| Spectrum frame | FFT of the audio, ~10/s, smoothed (FIL) and raw (RAW), linear/log is a client choice; mark/space/centre Hz |
| Quality (CRF) | crest-factor figure: peak-to-peak / std of the narrow-filtered signal, mapped 2.83 -> 100, ~7 -> 0 (calibrate on recordings); per line and averaged per message; history at 1/s |
| Sync state | red (out of sync) / yellow (pre-sync) / flicker (phasing) / green (full sync); DATA = valid words arriving |
| Controls | resync, autotune on/off with manual centre, polarity forced normal/inverted/auto, channel frequency, unshift-on-space (new decoder option) |
| Scope taps | on demand, 10 Hz: raw audio, filtered mark/space, envelope/soft symbols, recovered bits |
| Process CPU | this process's CPU share |
| Segmenter | splits the character stream into records: ZCZC..NNNN messages, incomplete messages, and unstructured fragments (text outside any message); applies the minimum-fragment-length option and the per-station logging exclusions |

## 5. Data model (file store, see internal/store)
- `messages`: id, channel_khz, received_utc, kind (message / incomplete / fragment), b1, b2, serial, navarea, station_id (nullable),
  station_label, distance_km, bearing_deg, quality_avg, comment (operator comment at reception), ident_method, ident_score,
  ident_candidates (JSON: top few with scores), manual (bool: B1/NAVAREA set by the operator, never re-identified), body_raw,
  body_corrected, version.
- `lines`: message_id, seq, utc, quality, text (raw, unreadable = `~`, control/shift markers preserved) so per-line stamps and
  quality survive.
- FTS5 index over `body_raw` + `body_corrected` for text search (combinable with all other filters).
- `stations`: as in the YaND file, plus `source` (imported / user), `enabled_for_logging`; `keywords(station_id, type GID/UID, word)`
  (no limit on the length of a list). Import/export use the file format of YaND, which has no length limit here.
- `settings` (key/value JSON), `syslog` (utc, level, text; trimmed at 10 000 lines), `quality_history` (utc, value; 1/s, thinned
  after a day) for the 1-8 h plot and per-day statistics.
- Deleting rows plus a Compact command (`VACUUM`). Maintenance deletes: older than a date, closer than N km, both, all UNID.
Statistics (minutes received per station per day/month, message counts, average quality) are SQL views over `messages`.

## 6. Station identification (own method, same keyword data)
Inputs: header letter B1 (if a valid `ZCZC <letter>` header), frequency, message time, body text, operator position.
1. Candidate set: stations on this frequency (with letter B1 if known).
2. Score = UID hit (station name/callsign present; strong, and partial fragments count) + GID hits weighted by how few stations
   share the keyword + a soft time-slot term (US stations often transmit outside their slot, so this is a small weight, wider for
   them) + a mild distance prior + history (stations already received here).
3. Best score above a threshold -> identified (method recorded: UID / GID / slot); below -> UNID; near-ties are flagged as ambiguous
   and the candidates stay visible in the record.
4. Operator override (B1 and/or NAVAREA edited in the Log): station, name, distance are recomputed, `manual = true`.
   Re-identification after a station-table update skips manual records.
B2 letters are shown with their ITU meaning (A navigational warnings, B meteorological warnings, C ice, D SAR/piracy,
E meteorological forecasts, F pilot service, G AIS, H LORAN, J SATNAV, K other navaids, L additional navigational warnings, V-Y special
services, Z no messages).

## 7. Word autocorrection
Same idea as YaND: words with `~` of 5-16 characters (at most half unreadable) are matched against a maritime vocabulary; the
result is shown in [brackets], several candidates as [A|B]; stored separately (`body_corrected`), raw text is never lost.
The vocabulary is built by `cmd/navtexvocab` from collected text and shipped as a plain text file that users can extend
(`internal/autocorr/maritime_en.txt`: WORD, tab, count; `#` comments). Sources: an existing vocabulary file (`-vocab`; the shipped list was seeded from the word list of another NAVTEX decoder), our own store (`-store messages.jsonl`) or plain text (`-text`). A corpus word needs 5-16 letters and must occur in at
least `-min-lines` (3) different error-free lines (no `~ * ? {}`; repeats of a broadcast count once); idle/phasing noise
like `WUXQPZ` is dropped. 490 kHz needs per-language lists, built the same way from their own text. Shift-reverser: the client selects a portion of a line and reverses
figures/letters; later, suggest portions where a run of figures/symbols sits in the middle of otherwise readable text.

## 8. API sketch
REST (JSON), viewers may GET, admin may write:
`GET /api/state` · `GET|PUT /api/settings` · `GET /api/audio-devices` · `POST /api/control/{resync|autotune|polarity|frequency}` ·
`GET /api/messages?freq&navarea&b1&text&from&to&limit&cursor` · `GET|PATCH|DELETE /api/messages/{id}` ·
`POST /api/maintenance/{delete|compact}` · `GET|PUT /api/stations` (+ `/import`, `/export`, `/{id}/keywords`) ·
`GET /api/schedule?freq&areas` · `GET /api/ephemeris?station&date` · `GET /api/stats?...` · `POST /api/report/list` and `POST /api/report/text` (record ids -> rows / NavtexDX text) ·
`GET /api/syslog`.
WebSocket `/ws` (server -> client): `status` (2/s: clock, level, quality, LEDs, offset, CPU), `spectrum` (10/s), `text` (each decoded
character group with its time and quality), `message` (stored/updated/deleted), `syslog`, `scope` (only after a subscribe message).
Settings changes apply live where possible; changing the audio device or channel restarts that channel.

## 9. Client
Tabs as in YaND minus Calibration: Spectrum (spectrum, current message, ticker), Log (filters, grid, text pane, shift reverser,
override), Schedule (with On Air Now, area selection, bearings), Signal (quality history 1/2/4/8 h, scope), Report (NavtexDX,
personal info header/footer, save/copy), Statistics, Ephemeris, Options, Database (keyword editor, maintenance, station import/export),
System Log. Fixed header: level, quality and CPU gauges, UTC clock with sun times, operational comment, audio input, autotune/lock,
UoS, frequency, polarity, resync, sync/data LEDs, latest-text ticker, and a schedule status bar. Viewers get the same screens with
edit controls disabled. Plain JavaScript modules and canvas drawing so there is nothing to build or install.

## 10. Milestones (each finishes with tests on the recording and, where relevant, live audio)
1. **Engine + store, headless**: live meters, sync states, quality, controls, segmenter; SQLite store; `navtexd` logs to the database
   from a WAV or audio device. Tests: recording -> 5 records (3 complete, 2 incomplete) + fragments as designed.
2. **Server core + first page**: HTTP/WebSocket, roles, settings persistence, header, Spectrum tab, live text.
3. **Log + Database + identification**: message grid with all filters, override, delete, text search; station table import/export,
   keyword editor, maintenance; identification v1.
4. **Schedule, Ephemeris, Options, System Log.**
5. **Signal (quality history, scope), Statistics, Report (NavtexDX).**
6. **Autocorrection and shift-reverser aids, multi-channel, packaging** (Windows service option, Linux systemd unit, single binary).

## 11. Open questions / risks
- Quality (CRF) definition and 0-100 scaling: tune on recordings; YaND's exact numbers are not reproducible.
- Vocabulary for autocorrection: needs a large sample (in progress); 490 kHz languages later.
- The station table and keywords come from the NAVTEX DX community; check redistribution terms before publishing the repository.
- Slot timing is unreliable for some stations (US): keep it a soft feature; consider learning actual slot usage per station from the log.
- SQLite in pure Go is slower than the C library but ample for this data rate; revisit only if statistics queries are slow.
- Exposure of coordinates: never sent to viewers; admin clients on the LAN see them in Options.

## 12. Decisions since first draft
- Store is the stdlib file store (`internal/store`), not SQLite; the SQLite risk note above no longer applies.
- Signal/Calibration tab and DX-A / DX-Atlas map are dropped (NavtexDX report stays). B1 and NAVAREA are manually editable overrides; overridden records are never re-identified.
- Quality is an inverse mapping of crest factor (`Meters.QualityNoiseCF`/`QualityGoodCF`); matching YaND is not a goal.
- Cloudflare tunnel: a tunnel makes every request appear to come from loopback, so peer address alone is not enough. Use a dedicated tunnel-only listener that is always viewer; additionally treat any request carrying Cloudflare/proxy headers (CF-Connecting-IP, X-Forwarded-For, ...) as remote/viewer, and check Origin/Host against an allowlist that includes the public hostname on writes. Cloudflare Access in front is recommended.
- Operator lat/lon lives only in server settings, never in the repo, never sent to viewers.
- Live data goes to the browser as **server-sent events** (`GET /api/events`) instead of a WebSocket: the Go standard library has no WebSocket and no third-party module can be fetched here. Traffic is server -> client only, so SSE is enough, needs no upgrade handshake and passes through Cloudflare tunnels; commands are ordinary POST/PUT requests.
- Roles (`internal/server/access.go`): admin needs a private/loopback peer address, no proxy headers (Cf-*, X-Forwarded-*, Forwarded, Via ...), a known Host name (defence against DNS rebinding), and the token if one is set. The tunnel listener (`server.tunnel_listen`) is always viewer. Writes also need `X-Navtex: 1`, a same-origin `Origin` and `Sec-Fetch-Site`.

## 13. Milestone 2 status (done)
`internal/app` (Runner: source + engine + store, live controls, settings saved in `<data>/settings.json`), `internal/server` (API, events, roles, embedded client in `web/`), `internal/astro` (sun times for the clock).
Client: header (level, quality, CPU gauges; UTC clock with sun times; comment; input; frequency; polarity; UoS; autotune + LOCK; carrier; Resync; SYNC/DATA LEDs; ticker), Spectrum tab (spectrum, current text, recent records), Options (generated from the option list), System Log.
API so far: `GET /api/state|events|messages|messages/{id}`, admin: `GET|PUT /api/settings`, `GET /api/audio-devices|syslog`, `POST /api/control/{resync|polarity|uos|autotune|carrier|comment|frequency|device}`, `POST /api/login`.
Testing aid: `navtexd -realtime -in x.wav` plays a recording at real speed; `NAVTEX_WEB_DIR=dir` serves the client files from disk instead of the embedded copy.

## 14. Milestone 3 status (done)
- **Identification** (`internal/ident`, `internal/catalog`): candidates = stations on the frequency (with the B1 letter if read, and the NAVAREA if the operator set it). Score = UID hits (10, +2 each further, cap 14) + GID hits (4 / number of stations on that frequency sharing the keyword, cap 8) + slot term (max 2, half for US stations; only used when B1 is unread, because every station with the same letter shares the slot) + distance prior (max 0.6) + history (max 0.5). A station is named when keyword evidence is at least 2 and leads the runner-up by 0.75, or when it is the only station with the operator-set area and letter. Otherwise the record stays UNID and the best candidates with scores are stored (shown in the Log, with a "Use" button that sets B1 and NAVAREA). Keywords: short ones (3 characters or fewer) must be whole words; a leading/trailing space makes any keyword whole-word; others match as substrings.
- **Station table**: `<data>/YAND_STATIONS.txt` in the exact YaND format (created from the copy built into the program if missing). Station ID = 1-based line number; after an import, "re-identify" refreshes the stored records. Keyword lists have no length limit (YaND's 300 characters is not kept: the table is navtexd's own file), duplicates dropped, stored in upper case.
- **Manual override**: editing B1 and/or NAVAREA (double-click in the Log grid, or the API) marks the record `manual`; the station is then looked up for that pair and re-identification keeps the pair.
- **Privacy change**: distances and bearings to known stations reveal where the receiver is (two or three of them pin it down), and so do sunrise/sunset times. Viewers therefore get neither, unless `operator.public_location_info` is turned on. (The first design had said viewers see distance and bearing; that was wrong.)
- **API added**: `GET /api/messages` with all filters (freq, navarea, b1, text, from, to, kind, unid, maxkm (admin), limit, offset, order), `GET|PATCH|DELETE /api/messages/{id}`, `POST /api/maintenance/{delete|compact|reidentify}`, `GET /api/stations`, `GET /api/stations/export`, `PUT /api/stations/{id}/keywords`, `POST /api/stations/import`, `POST /api/reverse`.
- **Shift reverser**: `sitor.Reverse` swaps letters and figures by code (D becomes `$` and back, J is not reversed because the decoder drops BEL/ENQ). The Log tab has a box where text (or the selected text) is reversed; nothing is stored.
- Not yet: autocorrection (milestone 6), automatic choice of which portion to reverse.

## 15. Milestone 4 status (done)
- **Line events**: the segmenter calls `OnLine` per finished line; the runner publishes `line` events (`{t,q,x}`) and the hub keeps the last 300 for `hello`, so the Spectrum text pane is line based and shows per-line quality when `logging.line_quality` is on (default).
- **Selective logging**: `<data>/selective_logging.json` holds the keys (`freq#area#b1#call`) of stations that are *not* stored. `Runner.Keep` is checked before the store; skipped messages are identified, logged in the System Log ("not stored (selective logging)") and dropped. Edited in Options (frequency filter, check/uncheck all). API: `GET /api/logging` (viewer), `PUT /api/logging` (admin).
- **Schedule tab**: 24 ten-minute slots by NAVAREA from the station table, per-area checkboxes (kept in the browser's localStorage), "On air now", optional bearings; a status bar under the tabs shows the stations on air now (same hint as YaND).
- **Ephemeris tab**: day/night bars for receiver and chosen station plus the station's slots and a now marker. `GET /api/ephemeris?station=ID&date=` (admin, or viewers only with `operator.public_location_info`). Latitude/longitude are shown read-only; they are set in Options.
- **Options**: grouped into collapsible sections with friendly titles; `operator.info` (name/equipment for reports) added; System Log has level filter, text search, follow and download (`GET /api/syslog.txt`, admin).
- Not yet: quality history and Scope, Statistics, NavtexDX Report (milestone 5); autocorrection, multi-channel, packaging (milestone 6).

## 16. Spectrum and Scope (milestone 5, first part)
- **Spectrum**: the carrier marker follows the selected input's `manual_carrier_hz` (`input.<source>.manual_carrier_hz`) when autotune is turned off (the runner now moves the carrier there) and can be dragged with the left mouse button (admin only); on release the value is stored (`POST /api/control/carrier`). LOG / LIN buttons (remembered per browser); LIN shows amplitude as a fraction of a full-scale tone. A subtle dotted line marks the level of a full-scale single tone (amplitude 1.0; `fs` field of the spectrum event, computed from the FFT window), with the margin of the signal peak below it; if the line is above the plot a small note says so. Spectrum values travel in tenths of a dB.
- **Scope** (`internal/engine/scope.go`, `GET /api/scope`, tab "Scope"): the demodulator offers its blocks (`Demod.OnBlock`) and symbols (`Symbol.Center`, sample index of the symbol centre). The Scope keeps 24 s of: audio (real baseband input), channel-filter output and envelope, one-symbol matched filters at the high and low tone, discriminator frequency, soft symbols and decided bits. Every lane is stored on the sample axis of the filtered stream and shifted for its own delay (audio by the channel filter's group delay, matched filters by half a symbol), so a decided bit lies under the signal that produced it. Sweeps are requested by the browser (`span`, `trig=rise|fall|none`, `pre`, `after`): the first trigger (bit edge, high tone = 1) whose window ends before the newest decided symbol and starts after `after` (end of the previous sweep; 0 = newest). One-shot asks for the head time and then waits for the next sweep; Free-run keeps requesting (it is unchecked by One-shot). Sweeps are about two seconds old because bits are decided with that latency. Any role may view the scope.

## 17. Header and layout in the style of YaND
- Header: three group boxes on one row. Left: logo (`cand_logo.png`, "CaND"; tooltip "Claude's attempted NAVTEX Decoder"), RESYNC text pushbutton, SYNC/DATA LEDs, three round dial gauges, NET (bytes per second sent to all clients) and USERS (`net` event every 2 s, also in `hello`). Centre (untitled): date, time + "UTC", Receive Location with "Sunrise: hh:mm / Sunset: hh:mm" (admin only), Operational Comment box. Right SETTINGS: autotuning ON + LOCK, carrier, UoS, audio input, frequency, polarity. The connection/role pills sit on a thin row below.
- One font family throughout (`--font` in app.css; canvases use it too).
- Quality dial/meter is smoothed with a first-order low-pass; `meters.quality_display_tau_s` (Options, default 1 s, 0 = off). The input level gauge has the same, `meters.level_display_tau_s` (default 0.5 s, applied in dB, clip flag unsmoothed). `meters.spectrum_show_unfiltered` switches the raw spectrum trace on/off (server then stops sending it); `spectrum_smooth` is limited to 0..0.99 (filtered = a*old + (1-a)*new on power). `meters.spectrum_show_channel` (default on) adds the `chan` array to the spectrum event: the spectrum of the narrow channel filter's output (what the demodulator sees), mapped onto the input grid and calibrated on tones so a tone in the passband has the same height in both traces; bins outside the filtered stream's bandwidth are -300 dB ("no data", the client lifts the pen). `input.watchdog_s` (default 10, 0 = off) logs a warning when a live input delivers no samples, or constant samples, for that long.
- Ephemeris defaults to the NAVTEX station nearest the receive location (admin only; needs operator position).
- The "on the air now" status bar is a fixed footer, visible in every tab. Tab order as in YaND: Spectrum, Log, Schedule, Signal (our scope), Report, Statistics, Ephemeris, Options, Database, System Log (Report and Statistics are placeholders until milestone 5).
- Settings fields of named-integer types (bit_order, polarity, unreadable) are reported as `enum` with the current name, so the Options drop-downs show the current value and save by name.
- While autotuning is on and no carrier is detected, the carrier marker is dimmed and labelled "searching…".

## 18. Live options
- `config.RestartNeeded(a, b)` decides whether a change restarts the channel; `config.IsLive(path)` is the same rule per option (a test cross-checks them for every option). Live: operator, logging, meters (display), segmentation, decoder decision/format options, carrier search/tracking, blanker threshold (not 0↔non-0), presence/timing thresholds, autotune and manual carrier. Restart: input, channel frequency, DDC, baud, tone spacing, channel cutoff, timing block length, blanker on/off, `output.*`. `server.*` needs navtexd restarted.
- `Runner.Modify` saves, and for live changes queues `Engine.Reconfigure(latest config)` on the decoding goroutine (components: `Decoder.SetConfig`, `Segmenter.SetConfig`, `Receiver.SetConfig`/`Demod.SetLive`/`Blanker.SetK`, spectrum rebuild). Header controls are just `Modify` now. A forced `bit_order` change drops the framing lock (a moment of resync).
- Options tab: live options apply and save when the edit is committed (green/red outline, no Save button); options with a "restarts channel" badge are batched under Save changes.

## 19. Autocorrection and shift-reverser aids (milestone 6, first part)

- **Package** `internal/autocorr` embeds `maritime_en.txt` (plus an optional `autocorrect.extra_words_file`, default `vocabulary.txt` in the data directory, reloaded on change).
- **Rule (as YaND):** a word of 5-16 characters with unreadable marks (`~`/`*`, at most `max_unreadable_percent`, default 50) is matched against the vocabulary; up to `max_candidates` (4) matches are shown as `[A|B|C]`. The raw text is never changed; the corrected body is stored in `Record.Corrected` (`cor`, lines joined by newline).
- **Wrong-shift suggestions:** runs of space-separated tokens with no letters whose `sitor.Reverse` yields a vocabulary word are returned in the message detail as `rv`.
- **Config:** `autocorrect.{enabled,min_word_letters,max_word_letters,max_unreadable_percent,max_candidates,extra_words_file}`, all live (no channel restart).
- **Decoder default:** `decoder.unreadable` is now `tilde` (a `~` per unreadable character), which is what the corrector needs.
- **API:** `GET /api/messages/{id}` includes `rv`; `POST /api/maintenance/recorrect` (admin) redoes the correction on the whole store. The Database tab has a "Redo autocorrection" button; the Log tab shows corrections in brackets, hover shows the received text, and an option toggles the display (localStorage `nx-cor`).

## 20. Carrier tracker safeguards

Field report (518 kHz, very weak signal): the tracker walked the carrier offset from about -5 Hz to -92 Hz (the lower tone) over 14 minutes. Demodulator timing stayed "locked" on noise, so the carrier was never forgotten, and the only search ran while no carrier was known.

- `receiver.track_max_excursion_hz` (default 30): the tracker cannot move the carrier further than this from where the search placed it.
- `receiver.search_verify_s` (default 8, 0 = off): while locked, the comb search is repeated on the recent signal at this interval. If its best position is at least 25 Hz away, has contrast >= `search_min_contrast` and scores at least 1.5x the current position, the carrier is retuned and the System Log shows "carrier re-acquired".
- Both are live options (prefixes `receiver.track_` and `receiver.search_`). Tests: `internal/fsk/verify_test.go`.

## 21. Header regrouped, continuous Log, report list (UI round after the first trials)

- **Header:** left box = logo, three dials, and under them date, UTC clock and sunrise/sunset; centre box = autotuning, LOCK, carrier and a small live spectrum (same drawing code as the Spectrum tab, own smoothing state, carrier can be dragged in either when autotuning is off); right box (no title) = audio input, frequency, polarity, UoS, RESYNC with SYNC/DATA LEDs, operational comment. The run-state text ("listening to ...") is now the tooltip of the three boxes.
- **Status bar (footer):** NET and USERS first, then the stations on air (no distance/bearing), then the live/role pills.
- **Message text** (ticker, current text, log text, reverser) is monospace, light green on a dark ground; the colour is the swatch at the right of the ticker (per browser, stored in localStorage `nx-msgcolor`, double-click resets).
- **Log tab:** one continuous list. Only the rows in view are in the table; the rest is two spacer rows, so 100 000 records cost the same as 100. Rows are fetched in chunks of 100 as they come into view. Up/Down move one line, PageUp/PageDown a page minus one, Home/End the ends; "Go to date" binary-searches the time-ordered list; "Most recent" jumps to the newest end. A click on B1 or Area opens the cell; Up/Down (or Enter, Tab) accepts a valid value and opens the same cell of the next record. The list is not reloaded while a cell is open, so stepping through UNIDs is not disturbed when an edit makes a record drop out of the filter.
- **Selection:** click, Ctrl-click (several), Shift-click (range, on any column). "Add to report" (toolbar, and in the record window) moves the selected records, in time order. Delete acts on all selected.
- **Report list:** every user, administrator or viewer, has their own list of record IDs, kept in their browser (`replist.js`, localStorage; nothing is stored on the server). "Add to report" in the Log tab (toolbar and record window) adds to it. `POST /api/report/list {ids}` returns the rows and `POST /api/report/text {ids, info}` the report text, for anyone; the server drops IDs that no longer exist and applies the usual viewer rules (no distances, no personal information).

## 22. Second UI round: Status tab, public location option, header layout, crash fix

- **Status tab** (leftmost, shown first) holds Current text and Recent records; the Spectrum tab keeps the large spectrum only.
- **`operator.public_location_info`** (Station page, live) replaces `server.viewer_position_hints`: when on, view-only users see sunrise/sunset, distances and bearings (Log, Schedule with its checkboxes, Report) and the Ephemeris tab. When off those items are not just empty but hidden (`hello.loc` false -> `body.noloc`). Toggling it sends a `location` event; connected viewers reconnect and get the new state at once. An old settings file with the obsolete key is carried over on load (the key is hidden from the option list via the `hidden:"true"` tag).
- **Header:** left box = logo, dials, date and UTC time in the same size, sunrise/sunset, comment; centre box = spectrum over the full box height with a narrow column (Auto, LOCK, "Carrier (Hz)", carrier value, spacer); right box = audio input, frequency, polarity, "Unshift on Space", RESYNC with SYNC/DATA.
- **"Failed to fetch" bug:** `autocorr.reversible` indexed a string by byte where the figure-shift text contains multi-byte characters (e.g. the pound sign); the handler panicked and net/http dropped the connection, which the browser reports as "Failed to fetch". Fixed (rune based, test added). Every request is now also wrapped so a handler bug gives a 500 with the reason and an `error` line in the System Log instead of a dropped connection.

## 23. Fixed-height page

The page is as high as the browser window (`100dvh`, but not less than 520 px, below which the page itself scrolls). Header, tab bar and status bar keep their height; the tab panel takes the rest, and anything taller scrolls inside the panel. Individual tabs still have some fixed-height elements (Log list, text panes, canvases); they are to be made to fill the panel tab by tab.

Filled so far: Status (in-progress message and recent records fill the panel; the list now holds the 60 newest records), Spectrum (graph fills the panel), Schedule and System Log (the inner table / text area fills the panel and is the only scrollbar). `operator.info` is a multi-line text box in Options. Log, Signal, Ephemeris and Database are still to do.

## 24. Record dialog, operator revisions, independent spectrum scales, report export

- **Status tab:** double-click a Recent-records row opens a read-only `<dialog>` (info plus scrollable text). The ◀/▶ buttons (or Left/Right keys) go to the next older/newer record; ×, Esc or a click on the backdrop closes it. The record is fetched by position (`/api/messages?limit=1&offset=i&order=newest`), so it works while new records arrive.
- **Revisions:** the received text (`lines`) is never changed. `Record.Revs` (`rev`, items `{l,s,e,o,n}` = line, start, end, old, new) holds operator replacements. `Effective(i)`/`EffectiveLines()` substitute each stretch as `<New>`; the `<…>` marks show in the UI (class `.revd`, tooltip "received: …"), in the dialog, in the report text and are what autocorrection and the reverser work on. `PATCH /api/messages/{id}` takes `rev:{op:"add"|"del"|"clear",…}`: `add` needs line `l`, text `t` (1–400 printable ASCII, no `<`/`>`) and either `s`/`e` or `find`+`occ`; overlaps are refused. Admin only. The detail response adds `eff`.
- **Log tab flow:** select text in the message (or click a wrong-shift suggestion) → "Use selection" → Reverse → edit the result → "Replace in message". The list of revisions has per-item "undo" and "undo all".
- **Spectrum scale:** the mini display and the Spectrum tab each keep their own LOG/LIN (`navtex.mini.scale`, `navtex.spec.scale`).
- **Report tab:** Personal info radios (Omit / As header / As footer, remembered per browser; admin only, since it is `operator.info`), "Save Report" (browser save dialog through `showSaveFilePicker`, or an ordinary download if the browser lacks it) and "Copy to Clipboard". Both use `POST /api/report/text` with `info` omit, header or footer: records in the order of `report.sort` (below), a header line per record (UTC, kHz, station, B1B2, Q, km if allowed, comment) and the effective text.

**Report layout (NavtexDX):** `report.txt` follows the NavtexDX sample: CR LF line ends; a title row and 64 dashes; one summary row per message (`YYYYMMDD HHMM kHz $<area><B1> CALL NAME,CC` with the distance right-aligned at column 59 and the comment in `[ ]`); a blank line, `RAW LOG`; then, per message separated by `---`, the summary row again and every line as `YYYY-MM-DD HH:MM:SS qq> text` (autocorrections as `[WORD]`/`[A|B]`, operator revisions as `<…>`), and a final `"  "` row. Personal info goes before the title row or after the last message. The suggested file name is `NDXyyyymmdd_hhmmss.TXT` (local time).

## 25. Audio clips

- **Purpose:** keep a stretch of the input for later analysis or replay with other settings, e.g. a weak signal that the decoder missed.
- **Ring buffer:** `internal/clip.Ring` holds the last `clips.before_s + clips.after_s` seconds (default 60 + 10) of the source samples as read, before any processing (float32; mono for real audio, I/Q pairs for I/Q). The memory is capped at 256 MB (the clip is then shorter; a warning is logged). Changing the clip options restarts the channel.
- **Request:** the header button "Save clip" (admin only, `POST /api/clips`) marks the moment; the clip is completed `after_s` seconds later (if the input ends first, what there is is saved). A second press while one is pending is refused.
- **Files:** `<data>/clips/clip_<start UTC>_<centre>Hz.wav` (32-bit float WAV) and a `.json` with start time (ms), sample rate, kind, centre/LO frequency, channel, carrier position and autotune state at the press, and the decoding-relevant options in force (`settings`; server, operator, display and clip options are left out). The `Database` tab lists, downloads and deletes clips (`GET/DELETE /api/clips[/name]`, admin only).
- **Replay:** `navtexd -in <clip>.wav ...` finds the `.json` beside it and takes the start time and centre frequency from it (unless `-set input.file.start_utc` / `input.file.centre_hz` are given), so the records get the original times.

## 26. Blended signal quality

- **Why:** the crest-factor figure (peak/rms of the narrow-filter output) reaches 0 at about 6 dB SNR in the 340 Hz around the carrier, while decoding still works down to about 4 dB and degrades gradually below that. A quality of 0 on a cleanly decoded message is not confidence-inspiring.
- **Eye measure (new):** the soft values of the last 200 locked symbols (2 s) are about +-A plus noise; the M2M4 estimator gives the decision signal power S = sqrt((3*M2^2 - M4)/2) and noise power M2 - S. This depends only on the decisions, not on any filter or reference band (the presence test compares the carrier band with bands 350 Hz away, which an external 800-1200 Hz filter attenuates, so that is not used for a figure). `10*log10(S/N)` is mapped linearly from `meters.quality_eye_low_db` (3 dB, quality 0) to `quality_eye_high_db` (15 dB, quality 100). It is not available while symbols are unlocked (nothing in the last 3 s, or fewer than 100 locked symbols).
- **Blend:** `Q = w*eye + (1-w)*crest` with `meters.quality_eye_weight` w = 0.8 while the eye measure is available, otherwise the crest figure alone. All three options are live.
- **Calibration** (100 s recording plus white noise, SNR in 340 Hz): clean-text recovery 99% down to 6 dB, 89% at 4 dB, 44% at 2 dB, none at 0 dB or below; old Q 66/47/23/10/2/0.2 at 20/14/10/8/6/4 dB; blended Q 93/89/85/82/75/58 at the same points and 39/21/6 at 2/0/-2 dB.
- Stored qualities of existing records and the quality history file are not recomputed.

**Status tab split:** the divider between the in-progress message and the recent records can be dragged (or moved with the arrow keys when focused); the width is remembered per browser and a double-click resets it to the default 30%. The recent-records table uses fixed narrow columns and shortens the Station text with an ellipsis.

## 27. Weak-signal framing: quick re-lock

- **Case (2026-10-03, clip `clip_20261003T081712Z`):** a fade of about 40 s. The decoder printed garbage, ended its word-framing lock after `unlock_bad_words` invalid words in a row, and then needed `lock_words` (10) valid words in a row to lock again. At a poor signal-to-noise ratio only a minority of words are valid 4-of-7 words, so that run did not occur until the signal was good again, and the text sent meanwhile was lost; YaND, which keeps its framing, printed it with `~` marks.
- **Reasoning:** the word framing (alignment, polarity, DX/RX parity) depends only on the bit clock, and the bit clock goes on through a fade. After a lock ends on invalid words, the same polarity and alignment are therefore the likely ones for a while.
- **Change:** `decoder.relock_words` (4) and `decoder.relock_window_s` (120 s): for that long after a lock ended, the framing locks again at the *same* polarity and alignment after only `relock_words` valid words in a row, and the DX/RX parity of the lost lock is reused (so text appears at once). Other alignments still need `lock_words`. A manual Resync forgets the remembered framing. On the clip the text "... ESTABLISHED AN AREA TO BE AVOIDED AROUND THE BERMUDA ISLANDS" now comes out (with errors) as it does in YaND.
- **Cost:** in pure noise, with the receiver's timing still locked (the user's sensitive timing settings keep it locked), a chance run of `relock_words` valid words at the remembered alignment occurs now and then: 60 s of noise gave 57 characters with 4 (3: 169, 0: 42), almost all `~` with the tilde policy. Alignment agreement of DX/RX repeats was tried as a lock criterion and rejected: at these signal levels neighbouring alignments agree about as often as the true one.
- **`decoder.unreadable`:** the options page offered only `nearest` and `star`, although the default is `tilde` (`~` as YaND prints it); the page could therefore not show or restore `tilde`, and `nearest` prints plausible-looking wrong letters for unreadable characters. `tilde` is now in the list.

## 28. Log tab: live updates keep the view

When a record is logged (SSE `record`, debounced 400 ms) the Log tab's `refresh()` no longer rebuilds the list from scratch.
It fetches only the new total and, in newest-first order, shifts the cached rows, the open edit cell (`L.edit.i`), the range
anchor and `scrollTop` by the change in the total, so the same rows stay on screen. With any row selected or an edit open the view is frozen: the visible rows never move, a new record
appears neither at the top nor at the bottom of the displayed area, and the view does not follow the newest rows, even when
scrolled to the top (newest first) or the end (oldest first); the scroll bar may adjust. Only with nothing selected does a view
at the top (newest first) or at the end (oldest first) follow the new rows. Selected rows are held by record id; the cache is refilled in place (no empty
flash); the record text pane is rebuilt only if the selected record's data actually changed; an open edit is applied
immediately (it is no longer deferred) and keeps its value, focus and caret. `render()` also restores `scrollTop` if the browser
clamped it while the focused cell was replaced, and Escape no longer scrolls the list (`focus({preventScroll:true})`).

## 29. Log tab: pop-up reader, distance window, filter indicator

- **Layout.** The Log tab no longer has a text pane under the list. The record grid fills the panel (flex), so the outer scrollbar is gone; only the grid's own virtual scrolling remains.
- **Record pop-up** (`<dialog id="log-dlg">`, `log.js`): opened by double-click on a row (detected as `click` with `detail == 2`, because the rows are rebuilt on the first click and the browser then sends no `dblclick`), Enter on the selected row, or the "Open record" button. Left/right arrow keys and the ◀ ▶ buttons step to the previous/next row *of the list as shown* (filtered, in the chosen order); the title shows the position ("12 of 83, filtered"). It holds the record info at the top (including the operator's B1 / NAVAREA fields and the comment), the text with the autocorrect switch and the revision list in the middle, and the shift reverser at the bottom, plus Add to report and Delete (after a delete the next record is shown). The Status tab's dialog is unchanged and has no reverser.
- **B1 / NAVAREA** are edited only in the pop-up (the click-to-edit cells in the grid are gone). Enter or leaving the field saves it (`PATCH` with `b1` / `area`).
- **Frozen view** (§28) still holds: an open pop-up is a selection, so new records never move the grid; the position shown in the title follows the shift.
- **Distance window.** `GET /api/messages` takes `minkm` as well as `maxkm` (`store.Filter.MinDistance`); either bound excludes unidentified records. The inputs are hidden when no operator position is set; an empty maximum means no limit.
- **Filter indicator.** The indicator shows the filter that is *applied* (the query used for the last Apply), not what is typed: pulsing amber LED (3 s period, static under `prefers-reduced-motion`), "FILTER ON · showing n of N", an amber bar on the filter panel and list border, and a dot on the Log tab. The Apply button is highlighted while the boxes differ from the applied filter. "+k new hidden" counts records that arrived since the filter was applied and that it hides (growth of the hidden count since Apply); it is kept current while another tab is showing (`liveCounts`, 1 s after a `record` event).

## 30. Connection messages and "server closed" notice

- **Console lines** (`internal/server/conn.go`): every event-stream connection prints `browser connected: <ip> (<place>) <browser> on <system> [role, via tunnel]   users N` and, when it ends, `browser disconnected: ... after <time>, users N` (`Server.Notify` can redirect the lines; default standard output). The address is the peer address, or behind a tunnel / proxy the first of `Cf-Connecting-Ip`, `True-Client-Ip`, `X-Real-Ip`, `X-Forwarded-For` (only logged, never used for roles; see §access). The browser comes from the User-Agent (`uaSummary`: Chrome, Edge, Firefox, Safari, Opera, Samsung Internet, curl; Windows, macOS, Linux, Android, iPhone, iPad, ChromeOS).
- **Place:** private, loopback, link-local and 100.64.0.0/10 addresses are "local network". Cloudflare's `Cf-Ipcountry` is used when present, plus `Cf-Ipcity` / `Cf-Region` if "Add visitor location headers" is switched on for the tunnel (Cloudflare dashboard, Rules > Transform Rules > Managed Transforms). Otherwise, for a public address with no city, the place is looked up at https://ipwho.is (3 s timeout, cached per address) only if `server.geo_lookup` is on (default off). That lookup sends the visitor's address to ipwho.is; it never delays the page, only the console line. A browser reconnecting (network glitch, or after the operator changed location visibility) shows as a disconnect and a connect.
- **Server closing:** on Ctrl+C / SIGTERM (also console close and Windows shutdown) the server sends a `bye` event to every browser, waits 0.4 s and closes; `main` waits for that (max 2 s). The page shows a red banner: "The server has been shut down. You have been disconnected. When the server is running again this page reconnects by itself; if it does not, reload it with Ctrl+F5." The browser's event stream keeps retrying, and the banner disappears by itself when the server's `hello` arrives.
- **Lost connection:** if the server dies without a goodbye (crash, kill, power, network or tunnel down) the page cannot be told; after 12 s of failed reconnects it shows "The connection to the server has been lost ... reload the page with Ctrl+F5". Same self-clearing.

## 31. Start-up behaviour

- Default input is the system's default audio device (`input.source` = device); `-in FILE` selects a file.
- The data folder defaults to `navtex-data` next to the executable (the current folder when run with `go run`). A copy of the
  program unpacked into its own folder therefore has its own settings and messages.
- `internal/dirlock` holds an operating-system lock on `<data>/navtexd.lock` for the life of the process (Windows: a file
  opened with no sharing; elsewhere: `flock`). A second copy on the same folder refuses to start, whatever the options.
  The lock vanishes if the program is killed.
- If the default web address is busy (no `-listen` given) the next nine ports are tried, then any free port; an explicit
  `-listen` is never changed.
- `server.open_browser` (default true) opens the interface in the default browser once the web server is listening.

## 32. Report text

- The **Report text** tab (`#tab-retext`, `report.js`) shows the report as generated for the list (header or footer included),
  in a monospace text box without wrapping, with a line and character count, and **revert**, **copy** and **save** buttons.
  It is a tab like the others: it can be moved into any tile (the layout preset "Log, Report and text" puts it under the Report).
  Everyone, viewers included, can edit it.
- The text **follows the list**: while it has not been edited, a change of the list or of the Personal info / include comments
  choices makes it again (the scroll position is kept). The text is not made while the tab is not on screen; it is made when it
  is shown.
- The edit lives in the browser only (`R.edited = {text, key}` in `report.js`; `key` is the list and choices the text was made
  for): it never touches the log records or the server. While the text is **edited**, a change of the list is asked about first
  (`NX.replist.guard`, set by `report.js`): OK discards the edits and goes on, Cancel leaves everything as it is. This covers
  Add to report in the Log tab (the message under the list says "not added" when refused), remove and clear in the Report
  tab, and the Personal info and include comments choices. A list change that is not the user's (records deleted from the
  log drop out of the list) keeps the edited text and says in the count line that the list has changed.
- **Revert** (asks first when edited) makes the text again from the list. The "edited text / revert" note of the Report tab shows
  the same state. Save and Copy (here and in the Report tab) use the edited text if there is one, with CRLF line ends like
  the generated report.
- The **Edit** button of the Report tab goes to the text box of the Report text tab when that tab is on screen. Where it is not
  (the plain tabs, or a layout without it), it opens a pop-up (`#rp-dlg`) that holds the same editor: the section `#re-body` is
  moved into the pop-up and back, as `#hdrbody` is for the Instruments tab, so every id stays unique. In the pop-up, Cancel
  (also the close button and Esc; it asks when something changed) puts back what was there when it opened; Accept keeps it.

## 33. Decoding channels

- There are four decoding channels (`config.Channels`), each with its own input, frequency, filter, blanker, timing, framing and decoder
  settings, and its own engine, scope, clip buffer, carrier and state. Channel 0 always runs; channels 1..3 are optional (`extra.N.enabled`).
- Configuration: channel 0 is the top-level `input`, `channel`, `ddc`, `receiver`, `decoder`, `segment` groups; channels 1..3 are the
  same groups inside `extra[0..2]` (JSON `extra`, settings paths `extra.<n>.*`; `Set` pads the array with nulls so other entries stay; `Load` migrates an old `second` group into `extra[0]`). `Config.ForChannel(i)` returns a single-channel configuration (the groups of channel i plus
  the shared options), which is what the source, the engine and the runner work on; `EditChannel` / `SetChannel` write it
  back. `channel.name` and `channel.comment` describe a channel: the name is shown in the system log tag and the channel
  selector, the comment is stored with every record received on it (after the operator comment, separated by "; ").
- Restarts are per channel (`RestartNeededFor`): a change that needs a restart restarts only the channel it concerns;
  switching `extra.N.enabled` starts or stops that channel. `Runner.Modify` marks the channels, `Runner.Restart`
  restarts the marked ones. While a channel is off, its settings are not validated and do not matter.
- API: the per-channel requests take the query `?ch=0..3` (default 0): `POST /api/control/{name}`, `GET /api/scope`,
  `POST /api/clips`, `GET /api/input`. `/api/state` (hello) has `chans`, an array of `config.Channels` objects (`controls`, `run`, `meters`,
  `text`, `lines`); the old top-level `run`, `controls`, `meters`, `text` and `lines` are channel 0 and stay for now.
- Events: `meters`, `spectrum`, `text`, `line`, `run` (state) and `controls` carry `rcv` (omitted = 0); a `record` event and
  stored records carry it too (`rcv` in the JSON-lines store; absent = 0). `GET /api/messages` takes `rcv=1..4` to filter.
- The page (`app.js`) keeps each channel's controls, meters, run state, spectrum, text and lines in `state.chans[i]`; `state.*`
  is the selected channel's (`state.sel`), so the existing display code is unchanged. One line per enabled channel under the header selects
  the channel (plus a "+ Add channel" chip for administrators that opens that channel's Options tab). The header has one small spectrum per enabled
  channel (LOG/LIN is a per-channel setting made on the Spectrum tab; a click on a small spectrum selects its channel and opens that tab; the small ones have no carrier readout or drag); each channel's line carries its Auto (auto-tune carrier) checkbox and LOCK LED
  (greyed out while Auto is off). Each spectrum's tooltip describes its own channel.
  The header controls, Save clip, the Signal tab and the Schedule/Ephemeris frequency follow the selected channel; the choice
  is remembered per browser (`nx-chan`). The Log tab has a Channel filter and a channel badge on the frequency, and the
  Status tab's recent records carry the channel, all only while more than one channel is on. The header Comment is shared.
- The system log tags the lines of a channel with its name or `ch1`..`ch4` (for example `[ch2] lock pol=+1 align=3`) as soon
  as more than one channel is on; with one channel nothing changes. The quality history (Statistics) is channel 0's.
- Each channel opens its own input. Two channels can open the same sound device when the driver shares it (virtual audio cables
  usually do); a radio serves one stream per address, so several channels from one radio need the shared-input feature (TODO). A WAV file can be used for either channel, which makes the feature testable without radios.

## 34. Damaged message starts and forced ID
- `segment.damagedStart` looks at each finished line of a fragment: if it ends with an identification group (two letters, two
  figures, each may be an unreadable mark) after a space, and the 3 or 4 characters before the space are ZCZC with marks for
  some characters or one character missing (at least two characters equal), the text before the token stays a fragment and a
  message starts at the token. `Record.StartFix` (store `sfix`) holds the token as received; the raw first line is kept.
  `Body()`, the header parser and the catalog skip the first line of such a record. `Runner.Correct` shows the token as
  `[ZCZC]` in the corrected text. Damaged starts inside a message (no NNNN yet) are not looked for.
- The reader pop-up lists the stations of the record's frequency that are on air at the minute it was received (a slot is 10
  minutes from a start time) and a drop-down of the other stations of that frequency. Use sends `PATCH {station}` for any
  record. `catalog.Enrich` marks a station that the text does not support (not among the candidates, or any station given to a
  fragment) with identification method `forced ID`.

## 35. Spectrum view center
- `channel.view_offset_hz` (per channel, live) moves only the center of the spectrum slice sent to the displays (kept inside
  the band). The receiver window, carrier search and DDC are always centered on `shift` = channel frequency minus the source
  center. Settings saved before this change (no `view_v2` marker) have the offset reset to 0 on load, since it used to move both.
- Controls (administrators): `view` (axis Hz; offset = hz - window center, limited to the carrier range), `viewreset`. `carrier`
  never moves the view; it is refused when more than `carrierReachHz` (1800 Hz) from the window center (`Runner.WindowCenter`).
- Measured on a recorded real-audio clip: the receiver decoded a message with the carrier 1800 Hz off the window center and
  failed at 2200 Hz (decimated rate about 4 kHz).
- Client: `CH.vr` is the range shown by the big spectrum (zoom and pan inside the slice, everyone); beyond the slice only
  administrators can pan, which sends `view` when the mouse is released. Dragging the carrier marker within 28 px of an edge
  scrolls the axis. The area outside the received slice is shaded.


## 36. Relative LO and shared inputs

- The LO of a live input (`device`, `hpsdr`, `stdin`) is stored as `lo_below_hz`: LO = channel frequency - `lo_below_hz`. The old
  absolute `centre_hz` of those sources is converted when the settings load (`migrateLO`; 0 meant "default" and is dropped).
  A WAV file keeps `centre_hz`, since the recording's centre is fixed. `-centre` on the command line is converted the same way.
- `input.shared_from` (0 = own input, 1..4 = channel number) makes a channel decode from another channel's stream. The owner must
  be on and have an input of its own (no chains). In the runner the owner creates a `source.Tap` after opening its input and
  publishes each block it reads; a sharer waits (up to 15 s) for the tap and subscribes, then runs its own engine with the same
  rate and centre (`shift` = its channel - the centre). Recordings are published blocking (no samples lost, the sharer is not
  paced separately); live inputs drop a block a slow subscriber has no room for. Restarting a channel also restarts the channels
  that share its input. The header shows "same input as <channel>".

## 37. Deleting with undo; record numbers in hex

- Every deletion (Log tab, or the maintenance delete) first writes the records to `trash.jsonl` in the data folder, one line per
  deletion ("batch"); if that write fails nothing is deleted. `POST /api/messages/delete {ids}` deletes a selection as one batch;
  `GET /api/messages/undo` says whether there is one (`available`, `count`, `at`); `POST /api/messages/undo` restores the last
  batch (original IDs, version + 1; an ID taken since gets a new one) and records the restore in the file. Undo can be repeated,
  newest deletion first, and survives restarts. When the store opens, batches older than 30 days are dropped, and the oldest
  ones beyond 64 MB. New IDs are always above every ID in the trash.
- Record numbers are still integers in the files and the API; the UI and the logs show them as `0x%08X` (`NX.hex`, `hexID`).

## 38. Log database dialog

- The Database tab's "Log database maintenance" section and `POST /api/maintenance/delete` are gone: deleting is done in the Log
  tab (with Undo). The Log tab has a **Database...** button (administrators only) that opens a dialog:
  - **Compact** (`POST /api/maintenance/compact`) rewrites `messages.jsonl` with one line per record, after copying it to
    `backups/messages-before-compact-<time>.jsonl` (the last three copies are kept).
  - **Export** (`GET /api/database/export`, optionally with the Log tab's filter parameters) downloads records in the file's own
    format (`{"op":"put","r":{...}}` per line).
  - **Import** (`POST /api/database/import?mode=merge|replace`, the file is the body). Merge adds records whose time, channel,
    kind and text are not in the log yet, with new numbers; replace makes the log exactly the file's records (numbers kept)
    after saving the old file as `backups/messages-before-import-<time>.jsonl` (all of those are kept). A file without
    records is refused and nothing changes.
  - `GET /api/database` gives the record count, file size and backups for the dialog. All of these are administrator-only.
- The filter of the Log tab is read by one function (`logFilter`) used by the list and the export.

## 39. Station table import / export

- The Database tab's station table block has only **Export table** and **Import table**. Import replaces the whole table; the file is
  parsed and checked first (a file without stations is refused), then the current table is copied to
  `backups/YAND_STATIONS-<time it was last saved>.TXT` (a `-2`, `-3` suffix if that name exists), and the confirmation says so.
  The result line names the backup.
- Removed for now: "re-identify records" on import, "Re-identify all records now" and "Redo autocorrection of all records"
  (`/api/maintenance/reidentify` and `/recorrect`). `Catalog.Reidentify` stays as a library function.

## 40. Monitor tab and compact header
- The Status tab is now **Monitor**: the channel rows (chip, frequency, input, comment, Auto, LOCK/SYNC/DATA LEDs, RESYNC, UoS, polarity, "+ Add channel") are its top part and the in-progress message fills the rest. Recent records, its splitter and the record pop-up (`recdlg.js`) are gone (the Log tab has the filters). The CaND logo is gone; the browser tab title is `navtexd`.
- Each small spectrum in the header has a row under it: chip (frequency; selects the channel) and the words LOCKED/MANUAL, SYNC, DATA. LOCKED/MANUAL is an admin pushbutton for autotune (LOCKED lit while the carrier is found; MANUAL is amber); SYNC is an admin pushbutton for RESYNC; DATA is an indicator. Viewers see the same words, not clickable. Narrow cells (container query) drop "kHz" and shrink the words so four channels fit.
- A click on a small spectrum selects the channel (and nothing else); a double-click selects it and opens Spectrum. Pressing LOCKED (Auto → Manual, admin) selects that channel and opens Spectrum so the carrier can be adjusted; Manual → Auto changes nothing else.

## 41. One undo stack; the log pop-up cursor; UI smoke test
- **UNDO acts on the last action, whatever it was.** `trash.jsonl` is a single stack of batches. Deletions push the removed records; edits (manual B1/NAVAREA, station "Use", comment, accepting reversed text or a revision) push the record as it was before (`Kind` "edit", `Desc` e.g. "B1 change", `RecID`, `Rx`). `Store.Undo` pops the newest batch: a deletion puts the records back, an edit restores the old version. Records are sorted by (Received, ID), so a restored record returns to its old place and keeps its number. Edits go through `Store.UpdateUndoable`; an edit made stale by a later one is refused rather than overwritten.
- `GET /api/undo` / `POST /api/undo` return `kind`, `desc`, `id`, `hex`, `rx` (the time of the *message*, not of the action); the response of an undo carries `ids`. The UNDO tooltip reads "Undo B1 change on message 0x… (date UTC)" or "Bring back deleted message … in its old place".
- `GET /api/messages/locate?id=&filters&order=` returns the position of a record in the filtered list, so the client can show it after an undo.
- **Cursor in log.js**: one helper (`pos()`) answers "where is the displayed record in the list"; stepping (left = chronologically earlier, right = later), `canStep()`, the "no longer in the filtered list" case and the counter all use it. Numbering rank = newestFirst ? n−i : i+1.
- **UI smoke test**: `tools/uitest/smoke.py --exe ./navtexd --wav clip.wav [--chromium path]` (Python + Playwright) seeds six records and checks numbering, stepping in both sort orders and after an edit removes a record, DELETE/UNDO, edit/UNDO, "Use selection", Ctrl-A and the Monitor tab. Run it after any change to log.js.

## 42. Advanced options hidden by default
- The Receiver, Decoder and Down-converter groups (of every channel) are not shown in Options, to keep casual users from being overwhelmed; the list is `ADVANCED` in `app.js`. Polarity and UoS stay available on the Monitor tab. Nothing changes in the configuration file or the settings API; this is display only.
- An administrator clicks the "admin" badge (footer) and types `sudo` (shows them) or `exit` (hides them) into the one unlabelled field, any case, then Enter. The Options tab is redrawn when the box is closed (unsaved edits are kept and the new view appears at the next visit). The choice is kept in the browser (`localStorage` `nx-advanced`), so it survives restarts of the browser and of navtexd but is per browser. While it is on, each channel page starts with a note saying how to hide the options again.

## 43. The log is a SQLite database

- **Why:** the first store replayed an append-only JSON-lines file into memory, so memory and start-up time grew with the log, text search built the text of every record, and compaction held the store lock. Logs from busy coastal stations can be many times larger than the one the first store was sized on, and people wanted a standard format they can open with other tools.
- **Driver:** `modernc.org/sqlite` (pure Go, no cgo; all four targets build). It is vendored for builds in the sandbox only (`go mod vendor`, not committed). `go.mod` needs Go 1.26.
- **Files:** `messages.db` (WAL mode, so also `messages.db-wal` and `-shm` while running) holds the messages and the trash. `syslog.jsonl` and `quality.csv` stay plain files. An existing `messages.jsonl` (and `trash.jsonl`) is converted the first time, in one transaction, in two passes over the file so that its size does not matter; both files are then renamed `*.migrated`, never deleted. A database that has ever held a record is never converted again.
- **Tables:** `records` (short rows, one readable column per field, times as ISO text in UTC, `deleted_at` and `batch_id` for the trash), `bodies` (same id: `text`, `corrected` and `data`, the whole `Record` as JSON, which is what the program reads back, so a new `Record` field needs no schema change), `batches` (one row per action Undo can take back) and `edit_history` (the record as it was before an edit). The text is kept apart from the short rows because every query scans them. Views for other programs: `messages` (the log, with times in `received_utc`), `message_lines` (every line with its time and quality) and `trash_messages`. `PRAGMA user_version` holds the schema version; the views are recreated when it is raised.
- **API:** unchanged (`Open`, `Add`, `Get`, `Update`, `UpdateUndoable`, `Delete`, `DeleteWhere`, `Query`, `Locate`, `Count`, `Undo`, `LastDeletion`, `Export`, `Import`, `Backup`, `Backups`, `Compact`, `CountByStation`, `Size`). New: `Trash(Filter)` lists deleted records (with `DeletedAt` and `Batch`) and `Restore(ids...)` brings back any of them, in any order. `Check()` runs the full integrity check. `Filter.where` turns a `Filter` into SQL; a test compares it with `Filter.match` on random data.
- **Delete and undo:** a deletion marks the rows (no copy is made) and adds a batch; the trash is emptied of what is older than `TrashKeep` (30 days) when the store opens, hourly after deletions, and in Compact. The 64 MB cap of `trash.jsonl` is gone. Record numbers are never reused (`AUTOINCREMENT`), so a restored record always keeps its number. Undo still takes back the latest action (deletion or edit); only deletions can be restored out of order (an out-of-order undo of edits would be ambiguous).
- **Trash view:** the Database dialog has a Trash section (`GET /api/trash?text=&limit=&offset=` lists deleted messages, the latest deletion first; `POST /api/trash/restore {ids}` brings back any of them and publishes a `restore` record event like Undo; both administrator-only). `Store.Trash` orders by deletion time.
- **Search:** `Filter.Text` is `LIKE` on the text and the autocorrected text (ASCII letters match without regard to case). It scans the texts; an FTS5 index was measured and left out for now (see the benchmark in the notes).
- **Backup and compaction:** `Backup` is `VACUUM INTO backups/messages-<reason>-<time>.db` on a separate connection, so writes and queries go on meanwhile. `Compact` empties the old trash, returns free pages to the system in small steps (`incremental_vacuum`) and truncates the journal; it takes no store-wide lock. Backups of earlier versions (`*.jsonl`) are still listed.
- **Safety:** `PRAGMA quick_check` when the store opens (skipped above 512 MB); a damaged file is refused with a message pointing at the backups folder. `synchronous=NORMAL` in WAL mode cannot damage the file when the program is killed.
- **Export and import** keep the JSON-lines format (`{"op":"put","r":{...}}`), so there is always a plain-text copy path. Replace imports also clear the trash (it belongs to the old log).
- Sections 37, 38 and 41 above describe the first store (`trash.jsonl`, `messages.jsonl`); where they differ, this section wins.

## 44. Carrier frequency in Hz, option names, one I/Q option
- **Frequency in Hz:** `Record.Channel` and the `records.channel` column hold the carrier frequency in Hz (518000, 4209500), so 4209.5 kHz is exact. Database version 2 converts a version-1 database when it opens (column, `bodies.data`, `edit_history.data`; `PRAGMA user_version`); records read from an old log or import with a value below 100000 are taken as kHz and converted. The browser API still speaks kHz (`ch`, `controls.channel`, the `freq` filter), as a number that may have a fraction. The `messages` and `trash_messages` views show `channel_khz` (4209.5). Stations (catalogue, ident) stay in integer kHz; the catalogue compares `FreqKHz*1000` with the record.
- **Valid channels:** `config.NavtexChannelsHz` (518000, 490000, 486000, 424000, 4209500); `Validate` rejects other `channel.frequency_hz` values, and the server's frequency control uses the same list.
- **Indexes:** one covering index `rec_filter` (received, id, channel, rcv, navarea, b1, kind, station_id, distance_km) serves the list, its total and the filters. `rec_time`, `rec_chan` and `rec_station` are dropped: the planner chose `rec_station` for counts and then read the table row by row (10 times slower at 100,000 records).
- **Option names:** the Options tab and the help write names in braces and in full, `{input.hpsdr.mirror_iq}` (a channel's own page leaves out `extra.N.`). `TestHelpOptionNamesExist` checks every `<code class="opt">{...}</code>` in `web/docs` against the options (`*` matches one word; a trailing `.*` a group).
- **I/Q:** the option that exchanges I and Q is `mirror_iq` for every source. Files with `swap_iq` migrate (`migrateMirror`) for the file, device, stdin, SDRconnect and SpyServer inputs with the same meaning; for OpenHPSDR the old value is ignored. Opening a source with it on adds a one-line hint to the system log.

## 45. Importing the logs of YaND
- **What is read:** `internal/yand` reads a YaND database (`YAND_DB.ABS`, table NAVTEXLOG) and a YaND reception report (`NDX….TXT`, its RAW LOG part). `yand.Kind` recognizes a file by its contents (`ABS0LUTEDATABASE`, or a report header line `YYYYMMDD HHMM kHz $NNx …`). The Database dialog's Import takes either (merge or replace, as for our own files: `Store.ImportRecords`), and `tools/yandimport [-o out.jsonl] files…` does the conversion on the command line to our export format. The DX-ATLAS `.csv` export of YaND is not read (not a log).
- **The `.ABS` layout, as far as it is used** (found by comparing two databases with what YaND shows; no database engine is involved):
  - 4096-byte pages; bytes 380..419 of each page are a header (`ABSP`, checksum, page type at 388). A page's *data* is the other 4056 bytes, put together. Type 10 pages hold fixed records; type 11 pages hold texts.
  - A NAVTEXLOG record is 118 bytes: `0xFC`, date (days since 0001-01-01, counting that day as 1), time (ms), frequency (kHz, 4 bytes), signal quality (float64), ID letter (2), message type (2), message number (5), NAVAREA (1), station (76, zero-ended; later versions add `    [antenna note]`), then 11 bytes: the page of the text (4), the number of the text in that group (2), 5 more. There is no distance: YaND computes it from its station table.
  - A text has a header with its length twice (22 bytes; 24 for the first text of a page, 32 when that text is longer than the page and its header names the last page). The first 380 data bytes of a page are used only by a text that goes on from the page before and the texts that follow it; the texts that start in the page begin at 380. A text that does not fit goes on at the start of the following pages (full ones, then its last), even when its header begins at the last bytes of a page. The "number of the text" counts through such a group: a text that follows the end of a long one is numbered on from it and is named by the page where the group began.
  - Each text is the lines `YYYY-MM-DD hh:mm:ss[ level]> text`, joined by CRLF, UTC. The level is a number in later versions of YaND. The text starts at the second the record was received, which is checked (a mismatch falls back to the text in that page that does start at that time; none: the record is imported without text).
- **Mapping:** time, frequency (4209 becomes 4209500), quality, B1 and B2 (`?` is empty), message number (`?`, `???`, and a number with unknown B1 are empty; one digit gets a zero in front), NAVAREA, station label, the antenna note into the comment. Lines keep their time and level. Kind: message (start and end seen), incomplete, fragment. The station is placed in our station table by label and frequency (`Catalog.Placer`): number, distance and bearing from the operator's position; a station that is not in our table keeps its YaND label and has no distance until a re-identification.
- **Real files:** a 13 MB database of 4,588 records read in 0.8 s; 36 records had no text in it (overwritten by YaND itself). A report gives no signal quality per record: it is the mean of the line levels.

## 46. Review: a tab, a pop-up, a selection
- **One body, two homes.** The reader (`#rv-body`: header with ◀ ▶ / Undo / Delete, the record info, the text, the shift reverser) is the section of the **Review** tab. When Review is not on screen (`NX.shown("review")`), double-click / Enter / the review button move `#rv-body` into the pop-up (`#log-dlg` > `#rv-host`) and back on close, as `#re-body` does for the report text (§32), so every id stays unique. Where the tab is on screen (a tile, or the active tab) it is used instead and no pop-up opens. `rvActive()` is "the pop-up is open or the tab is on screen"; all the reader's updates (title, arrows, delete, undo, the reversal box) use it. CSS for the body is on `#rv-body`; only the pop-up's frame is on `dialog#log-dlg`.
- **The tab follows the Log's selection** (`select()` paints the reader whether or not it is visible). Its ◀ ▶ step the Log's selection (same as the Up / Down keys), Delete / Ctrl-Z while the focus is in the reader act on the record it shows. Presets *Log and Review* and *Log, Review and Report* (`layout.js`).
- **Following the newest record.** `refresh()` keeps the selection where it is when records arrive, except when the reader is active (`rvActive()`), shows the selected record, one record is selected (no `L.scope`), and that record was the newest of the list before the refresh (index 0 newest first, `total-1` oldest first; from the row cache, else `pos()`): then, if the total grew and `reviewBusy()` is false (no focused input/select/textarea in `#rv-body`, nothing in the reverse box, no text selected in `#rec-text`), it calls `selectIndex()` on the new newest row. So that this also works with the Log hidden behind the Review tab in the same tile, the `record` listener refreshes when the Log is on screen or the reader is active; while hidden, the table's place is kept in `L.top` (shifted by the new rows, or set to the new record when the selection follows). (User request, 2026-12-17.)
- **Redraws that keep work.** New records change a record's identification evidence (`why`: margins, rivals) a little, so `refresh()` → `reloadRecord()` found the record changed and `showRecord()` rebuilt the text, clearing a selection being marked for the reverse box, and rebuilt the info fields, losing a half-typed comment. Now `showText()` runs only when `textKey(r)` changes (the record without `why`, except `why.words` while the evidence is open; the display check boxes; the role); a pending asynchronous paint checks the key instead of the record object; code that writes the pane otherwise (no record, an error, "End of list") clears `L.textKey`. While an input of `#rec-info` / `#rec-ident` has the focus, `reloadRecord()` only notes the id (`L.reloadLater`) and redraws on `focusout` from `#rv-body`.
- **Review selected.** With two or more rows selected, the review button, Enter and the right-click item "Review selected" read only those. `L.scope = {items: [{id, i}], k, gap, removed}` is a snapshot taken when reading starts (`scopeItems`: indices from the row cache, else `/api/messages/locate` for up to 40 ids, else a scan of the list), in list order; `i` is the list index, refreshed (`freshIndex`) before the table is scrolled to a record. Stepping and the position text ("n of m (selection)", counted in time like the list) use `L.scope` instead of the list; the table's selection stays as it was. A delete removes the record from the set (`removed` remembers it) and shows the next one in the direction of the last step, else the page "End of selection"; Undo of a deletion puts the record back into the set. `gap` has the same meaning as `L.gone` for the list: the position is between two records, so the arrows go to the neighbours on either side. A plain click or key in the table, a reload (filter, order) or closing the pop-up ends the scope.
- **End of list.** After a delete in the reader the next record in the direction of travel is shown (down the list when nothing was stepped yet); with none left the reader shows "End of list" (`L.end`, delete and Add to report off) instead of showing the last record twice.

## 47. Columns of the Log list
- The columns are a table in `log.js` (`COLS`: id, label, default width, tip, a cell builder, `loc` for the ones that need the receiver's position, `off` for the ones hidden by default). `render()` builds each row from the visible columns, in the operator's order; the spacer and placeholder rows span that many columns. The header (`#log-head`) and the `<colgroup>` (`#log-cols`) are rebuilt by `buildHead()` when the visible set, an order or a width changes, or when the position becomes known or unknown (checked at every `render()`).
- `#log-table` is `table-layout: fixed`: widths are the `<col>` widths in pixels, the Station column has none and takes what is left (so narrowing it is how room is made); the table is at least as wide as the columns need and the list scrolls sideways beyond that. Nothing wraps and every row stays 22 px high, which the virtual scrolling depends on; long values are cut with an ellipsis (Station also has a tooltip).
- Header gestures (pointer events, no HTML drag and drop): dragging a title (after 6 px) moves the column, dragging the right-edge handle resizes it, a double-click on the handle restores the width, right-click opens the column menu (the context menu's element, kept open while ticking) with "Original columns". The last visible column cannot be hidden. There is no sorting by column (the list is a time-ordered, paged server view).
- Kept in `localStorage` (`nx-logcols`: `order`, `hide`, `w`); unknown ids are dropped and a column added in a later version appears next to its neighbour at its default visibility.
- New data for the columns: the list rows now carry `sc` (identification score, `recordMsg.Score`); `brg` was already there.

## 48. Named layouts
- **Width.** A layout needs `PERCOL` = 450 px of window width per column (2 columns 900, 3 columns 1350); in a narrower window the
  page shows the plain tabs until it is wide enough again, and the choice is kept. (Before December 2026 one limit, 1400 px,
  applied to every layout, and below it the Layout menu was hidden, so on a 1280 px window, or 1920 px at 150 % scaling,
  there was no menu at all and no sign of why.) The menu is never hidden and has a fixed width; a layout that does not fit
  the window has "(needs N px)" in the menu, and while the chosen one waits for a wider window the menu is grey and italic
  (class `narrow`) and its tooltip gives the window width and what the layout needs. Crossing a layout's width on a resize
  relabels the menu and enters or leaves the tiles.
- **Tab bar fit** (`fitTabs`): the bar's width depends on the window, the layout (the plain tabs sit in a column of at most
  1200 px) and which tabs are shown, so it measures itself (class `measure`: tabs at full size, the menu 10 px from the last
  tab): full size, then `t1` (tab padding 8 px, menu 170 px), then `t2` (5 px, 140 px); if even `t2` does not fit, `wrap`
  puts the tabs on two rows with whole labels, the menu and Help at the end. Measured again on resize, when the bar's size
  changes, when a tab appears or disappears, and when the fonts have loaded. Tabs have a tooltip with their name.
- Besides the built-in presets and the working copy "my layout" (`nx-layout-mine`), the operator can save the layout on screen under a name: Layout menu > "Save this layout as…" (also in the tile's ⋮ menu). The saved layouts are in `localStorage` (`nx-layouts`: `[{name, cols}]`); the current choice is `nx-layout` with `name` `"u:" + name`. Names are 1–32 characters, compared without regard to case, must not be a built-in name ("tabs", "my layout", a preset's name); saving under an existing name asks before it replaces it.
- A saved layout is never changed by editing: changing it in a tile turns the screen into "my layout" (the same rule as for the presets), and saving again under the same name updates it. Choosing it copies it, so it is as it was saved.
- "Delete a layout…" opens a menu (the tile menu's element, anchored at the select): delete a saved layout or "my layout" (each after a confirm), or *remove* a built-in preset from the menu (`nx-layouts-hide`; the preset still works while it is the current one, and "Restore built-in layouts" brings them back). Deleting the layout that is on screen keeps what is on screen, as "my layout" (replacing the previous working copy); deleting "my layout" while it is on screen goes back to plain tabs.

## 49. Moving tabs between and within tiles
- A tab title in a tile's strip can be dragged (pointer events, after 6 px; a plain click still picks the tab). While dragging, the tile under the pointer is outlined (`.dropin`); over its header a bar also marks the place in the strip (`.dropl` / `.dropr`), over the rest of the tile the tab goes to the end of the strip, and over the body of the tile the tab comes from nothing changes; `dropAt()` finds the tile and the index from the rectangles. Dropping calls `moveTab(k, tile, idx)`: the tab leaves every row's list and is inserted in the target row before the tab that was at that place (tabs that are in the layout but not offered now keep their positions in the row's list), and becomes the tile's shown tab. Dropped where it was, it only becomes the shown tab; otherwise the layout becomes "my layout" (as for every edit). A tile left without a shown tab by the move is closed, as with the + button. Escape cancels; a click that ends a drag does not pick a tab (`dragEnd`).
- The notes at the top of the Report tab and in the Report text tab are gone; the latter's text is the tooltip of the Report text tab's top bar.

## 50. A shared grid: the Log columns and the station list
- `grid.js` (`NX.grid`) holds what §47 describes for the Log list, and is used by both tables: the column table (id, label, width, kind, `cell`, `val`, `out`, `loc`, `off`), the choice of columns, order and widths kept in `localStorage`, the header gestures (drag to move, edge to resize, double-click for the original width, right-click for the column menu) and the shared popup menu (`NX.popup`). The Log passes `cols` and `change`, and turns sorting and filtering off (its list is a time-ordered, paged server view, with its own filter panel).
- The station list turns on `sortable` and `filterable`: all 260 or so stations are in the browser, so sorting and filtering are local (`G.rows(list)` returns the rows that pass the filters, in the sort order). A column title click cycles ascending / descending / none (Shift-click: a further sort key, up to four); blanks always go last. Each column's ▾ opens a filter panel (`.gridpop`): number and date columns have a smallest / largest value (a date is a whole UTC day), text columns a contains / begins with / equals test, and every column has an Excel-style list of its values with counts, whose unticked values are left out (what is stored is the *left-out* set, so values that appear later are shown). The list shows the values of the rows that pass the other columns' filters. Filters work on the rows left by the frequency choice and the search box (`source()`); a filter of a column that cannot be shown (distance without a position) is ignored. Sort and filters are kept with the columns (`nx-stcols`, `nx-stcols-view`).
- New data: `GET /api/stations` also gives, per station, `heard` (the records of the log identified as it, from `Store.HeardByStation`, one grouped query) and `last` (when the latest began, ms). The station list's extra columns are GID and UID (counts), Heard, Last heard and Country (the last two off by default). Call sign `___` (none) sorts and filters as blank. *copy* and *CSV* give the rows shown with the columns shown (`G.text`), for a spreadsheet.
- **Bearing wraps.** A column marked `circ` (Brg) treats a range whose first value is larger than the second as the span through north (350 to 10 keeps 350-359 and 0-10); the filter panel says so. Nothing else is circular.

## 51. Chinese channels: a line end returns to the letters shift
- The national service on 486 kHz sends every character as three letters (see `gbcode`), so its text never needs the figures shift; only the header does (B3 B4 of `ZCZC AA26`, the date-time group), and the stations do not send a letters shift after those digits. The decoder stayed in the figures shift, so a whole message came out as digits and signs, and every H (no printing figure in that shift) as `~`. A Tianjin message of 18 Nov 2026 was lost this way.
- `isChinese(hz)` in the engine (486 kHz within 1 kHz) sets `sitor.Config.UnshiftOnLine` (not an option, not in the settings file): the soft framing's combiner (`softlock.Params.UnshiftOnLine`) and the hard framing's interpreter go back to the letters shift at every CR or LF. The header digits are still read as digits. Set when the engine is made, so a change of the channel frequency (which restarts the channel) follows. Other frequencies are unchanged.
- First version (build 173) ignored the figures shift altogether; that turned the header numbers into letters (`AAWY` for `AA26`, `BETP` for `BE50`) and the time group into characters. Dropped for this rule.
- Not affected: records already stored (their lines stay as received); `unshift_on_space` (the soft framing never used it, and the Chinese text has no spaces).

## 52. The Chinese reader: end of message, stray blanks, header digits, reading again
- `gbcode.DecodeChinese` is `Decode` for text known to be of the national service (the 486 kHz channel). The runner and the catalog use it for `rec.Channel == 486000` and for nothing else.
- **End of message.** The text ends at three full-width N in a row (`AIZAIZAIZ`, the fourth is taken to be one even if damaged); what follows is not read as units. If it holds the plain `NNNN` (Tianjin sends it in the same line, without a line break, and read as units it came out as `腚腚`) it is shown as ` NNNN` after `ＮＮＮＮ`. Without the full-width marker a trailing `NNNN` is set aside the same way. Applies to `Decode` too.
- **Stray blank.** A line with a blank in it (noise that made a letter the space code) was not a unit line, so it stayed as the letters received (the number lists of the Dalian 北部航警, for instance). With known text a blank counts as an unreadable letter (`~`), a blank at the end is dropped, and a line with more than one blank in twelve letters is still words and is left alone.
- **Header digits.** The stations send the digits of the header (B3 B4) and of the date-time group in the figures shift and no letters shift after them. Build 173 read them as letters (EAIY, WYQQQIQYQI); `digitLines` gives `EA86` and `2611181618` back (P Q W E R T Y U I O are 0 to 9) for the `ZCZC` line and the line after it. Digits already there are left alone.
- **Reading again.** The text (`Corrected`) is made from the raw lines, which are never changed, so stored messages can be improved. Log tab > Database > "Read the Chinese messages again" (`POST /api/maintenance/reread-chinese`, `dry` counts only) makes `Corrected` again for every record of 486 kHz and gives a header number stored as letters its digits (`Serial`); a backup is saved first and Undo takes it all back as one action. The raw first line stays `ZCZC EAIY`.

## 53. No "looks Chinese" test on other channels
- `gbcode.Looks` is removed. It read a message of another channel as Chinese when at least 30 letters of blank-free lines read as common characters (half of the units or more), so that a log from another program or a wrong receiver frequency would still be read. The Santa Marta forecasts of 10 and 19 Nov 2026 (490 kHz, Spanish) passed it by their position lines (`NW 16-15.0N 081-40.2W`), 50 % each: the catalog then took 486 kHz as the frequency and found no station for B1 `K` ("No station of this frequency fits B1 K"), and the corrected text was garbled. Of 9,444 stored messages of other channels those were the only two.
- Only a message with `Channel == 486000` is read as Chinese, in the runner (`Correct`) and in the catalog (`textAndFreq`). `gbcode.Decode` (strict) remains for the tests.
- A stored message that was hit is repaired by Log > Database > Identify again; its text is made again from the raw lines by the next correction (the raw lines were never changed).

## 54. Keyword editor: unsaved edits, no length limit; Log view kept in a tile; Santa Marta keywords
- **Unsaved keyword edits (db.js).** Moving to another station, or from GID to UID (or back), with a keyword list that was changed and not confirmed used to drop the edits. Now `leaveOk()` asks first: OK saves them (and goes on if the save worked), Cancel offers to discard them (OK) or to stay with them (Cancel; the GID/UID choice and the selected station do not move). Closing or reloading the page with unsaved edits gets the browser's usual warning. The count line says "(not saved)". A reload of the station list (after an import, for instance) keeps edits that are not saved.
- **No limit on a keyword list.** `MaxKeywordChars` (300, from YaND's file format) is gone: `SetKeywords`, the merge of an imported table (`ImportMerge`, no `skipped` count any more), the editor's counter and `/api/stations` (no `max_keyword_chars`). The table is navtexd's own file (`navtexd_stations.txt`); its lines may be long (the reader's buffer is 1 MB per line).
- **Log view kept in a tile.** A tab that is hidden and put back in its tile (the other tab of the same tile was shown meanwhile) loses its scroll position (the section is moved in the page). log.js remembers the last scroll position of the list (`L.top`, only while it is on screen) and puts it back when the tab is shown again (`NX.tabs.log`). Checked in a tile with a headless browser: 60000 px before and after (0 without the change).
- **Santa Marta (CLM) keywords** in the addendum (a fresh table has them; Stations > Import > merge adds them to an older table): 490 kHz K: GID `COLOMBIA, CARTAGENA, SANTA MARTA, AVISO COSTERO`, UID `CARIBE COLOMBIANO, XSX`. 518 kHz C (trial): GID `COLOMBIA, CARTAGENA, SANTA MARTA, CARIBBEAN SYNOPTIC, CARIBBEAN`, UID `COLOMBIAN, XSX` (the Spanish words of the 490 kHz list are not given to the 518 kHz station: it only sometimes sends the 490 kHz messages). They tell Santa Marta from Grindavik, which shares 490 kHz, K and the slot.
- **Keywords the operator added** to 12 rows of the Canadian and US stations (490 kHz D, J, V; 518 kHz A, C, E, F, G, N, Q, R, U: sea areas, forecast codes such as `FZNT23`, French words of the Canadian stations, `VCS`, `CHEBOGUE`, ...) are in the addendum, which replaces those rows of a fresh table and, merged in, adds the missing keywords to an older one. `ANTICOSTI-N` and `-S` replace the shipped `-NE` and `-SO`: a keyword is looked for as a part of a word, so each also finds the longer spelling.

## 55. The station table: shipped table plus the operator's changes (overlay)
- **Why.** One table file mixed what the program ships with what the operator changed, so nobody could tell which keywords were whose, an upgrade reached an old table only by an import, and a correction of a shipped row (a slot) or a removed keyword needed "replace", which also dropped the operator's own keywords.
- **Two owners.** The shipped table (`default_stations.txt` with the addendum merged over it, embedded) is never edited on disk. The operator's changes are `<data>/navtexd_user.json` (`catalog.Overlay`, `overlay.go`): per shipped station (by key `frequency#NAVAREA#B1#call`) the keywords added and removed (`add_gid`, `del_gid`, `add_uid`, `del_uid`) and `row` (the 15 fields before the keywords, when any differs from the shipped row); `hidden` (shipped stations the operator removed); `extra` (the operator's own stations, one table line each). The effective table is `build(overlay)`: the shipped stations in their order without the hidden ones, with the changes applied, then the operator's own. The order of the rows is therefore the program's.
- **The file.** `<data>/navtexd_stations.txt` is still written (YaND format, for other programs and spreadsheets) after every change; the overlay records its SHA-256 (`file_sha256`). At the start (`Open`) and on "Identify again" with "read the station file again" (`ReloadFromDisk`), a file whose checksum is not the recorded one was changed from outside: it is saved in `backups/` and `derive` turns its differences from the shipped table into the new overlay (a shipped station that the file lacks becomes hidden). A file that matches is not read at all, so an upgrade of the shipped table reaches the operator's table at the next start with their changes kept.
- **Every change goes through the same path.** `SetKeywords`, `RevertKeywords` ("Shipped list"), `Import` (replace), `ImportMerge` and the reload all end in `adopt(table)`: `derive` the overlay from the table, `build` the effective table from it, write both files. A station list entry carries `own_gid`, `own_uid`, `del_gid`, `del_uid`, `extra`, `row_edit` and `edits` (the "Mine" column).
- **First start with an old table** (no overlay, or a `YAND_STATIONS.txt` of an earlier version): the shipped table may have gained stations, keywords and corrected rows since, and that is not the operator's removal. So `derive(..., first=true)` takes a shipped station that the file lacks as not removed; a shipped keyword that the file lacks as removed only when the base table (`default_stations.txt` alone) has it too (the keywords of the addendum come back); a keyword of the file that the base table had and the shipped table dropped as not the operator's; and a changed row as the operator's only when it differs from the base row of a station that the base table has. What the operator's file adds (keywords, stations) is kept. The notice at the start says how many keywords were added and removed, and where the old file is saved. (A keyword that an earlier addendum shipped and a later one dropped is taken as the operator's: it shows as one in the editor.)
- **Editor.** The keyword list shows shipped keywords plain, the operator's in blue, and a shipped keyword that the operator removed struck through, with a button to put it back (an unsaved removal shows struck through at once). "Shipped list" gives a list its shipped keywords again (`PUT /api/stations/{id}/keywords` with `revert: true`). The Stations table has a "Mine" column (number of changes; filter it for 1 or more to see every station that differs from the shipped table).
- **Station rules (stage 3).** What the operator may change of a *shipped* ("embedded") station is only its keywords, or whether it is in use. Name, country, position and times are the program's: `derive` takes nothing but keyword differences, deleted stations and new stations from a station file, an import or the legacy file, and says (startup notice, import result) when a file changed more. A shipped station that the operator deletes (`DELETE /api/stations/{id}`, `RemoveStation`; overlay `hidden`) **stays in the table** (`Catalog.dead`), shown blue and struck through, kept for the log and the lists, but `ident.NewActive` leaves it out of identification and `navtexd_stations.txt` does not have it (so an outside edit that lacks a station deletes it). Its keywords cannot be edited. A station of the operator's own (`POST /api/stations`; `Overlay.Extra`, one table line each; key space `U#<key>`, so it never collides with a shipped station of the same letters) is blue; it needs a name, a position, a time and a call sign (`___` if none), a frequency of the program's channels (490, 518, 486, 424, 4209.5), and **a frequency, NAVAREA and B1 letter that no station in use has** (`triple`). Its fields (not the key fields) can be edited (`PUT /api/stations/{id}`); deleting it removes it. Restoring a deleted shipped station (`POST /api/stations/{id}/restore`) also drops its keyword changes and **deletes the operator's own stations with its triple** (`GET` of the same path says which, for the confirmation): the shipped station is back as if the own one had never been. Log records keep the key they were made with (label, distance and bearing at that time), so earlier entries do not change; only live lookups (station panel, Heard counts, station filters) use the table, and a key that names nothing shows the stored label. Reverting: "Restore original" under the keywords gives one station back as shipped (GID and UID together, and undeleted; `RevertStation`); "Restore original table" (`POST /api/stations/revert`, `RevertAll`) removes all own stations, restores all deleted ones and drops all keyword changes, after saving the table in `backups/`. Import: *replace* makes the table equal to the file (shipped stations the file lacks are deleted, keyword lists are the file's, unknown stations become own, conflicting ones are skipped and listed), *merge* only adds keywords and new stations (`ImportMerge`). `fixKeys` follows a release that changed only a call sign (same frequency, NAVAREA, B1 and name) so the operator's changes carry over; other overlay keys that no shipped station has are kept, applied to nothing, and listed in the startup notice. The list shows own stations blue, deleted ones blue and struck through, modified ones tinted, and the Mine column says `own`, `del` or a bullet and the number of changes; viewers see the same, without edit.

## 56. Letters with no figure keep a mark in the figures shift (all channels since December 2026)
- In the figures shift the letters D, F, G, H and J have no printable figure (CCIR 476 / ITA2: D is WRU, F, G and H are for national use, J is the bell). The soft framing printed `~` for D, F, G and H, and dropped J, so the letter was gone: reversing a stretch received in the wrong shift left `~` in the reversed text, and the Chinese reader shows every unit that holds one as an unreadable character. Record 0x3189 (Tianjin, 19 Nov) showed it: the long body line is one transmitted line, so the line-end return to letters (section 51) never came, and about 430 characters after `...CWWEMD` came out as figures; each `AH` (the start of the digits and symbols of the Chinese code) read `-~`, 63 of the 73 unreadable marks of the stretch.
- The soft framing prints, in the figures shift, **D `$`, F `!`, G `&`, H `#`, J `;`** (`textmark.Figure`, the usual teleprinter marks). This began on the 486 kHz channel only (with `UnshiftOnLine`, section 51) and is on for every channel since December 2026. `~` now means only that no valid code was received. The marks do not go through the "unreadable character" setting.
- The "two copies each look valid but differ" mark was `!`; with the marks it is `@` (`textmark.Conflict`). `?` was not free: it is the figure of B.
- `sitor.Reverse` reads the five marks as their letters (and `£`, the older mark of H, still as H); letters F, G and J reverse to `!`, `&` and `;`. The reverse box in Review therefore restores every letter of a stretch, on every channel.
- **Every channel** (December 2026). The character conventions are in one leaf package, `internal/textmark`; every reader of decoded text asks it (`IsUnreadable`) instead of keeping its own list. A figure mark counts as unreadable wherever `~` did (identification's fuzzy keywords, autocorrection, the damaged ZCZC/NNNN of the segmenter and the console parser, the channel comparison, the fragment word count, the eval harness's unreadable count), so nothing that reads the text behaves differently; `@` does not count (it was `!` before, which never did). The vocabulary's clean-line test now refuses the marks (it took `&` and `;` as punctuation). Checked on the 19 corpus clips at hand: the decoded text equals the old text when `$ ! & #` are read as `~`, `;` is dropped (J in the figures shift used to print nothing) and `@` is read as `!`; decoded through a Runner, all 105 stored records have the same station, header and identification, and their texts differ only by the marks. The eval baselines change wherever a mark appears (and the unreadable counts, which now include the marks on 486 kHz too): regenerate them with `navtexeval -update`.
- Stored records stay as received: the letter was never kept, so the maintenance reread cannot recover it.
- Not done: the body of a Chinese message staying in the figures shift to the end of the line (the cause, not the loss); the reverse box does not preview the decoded Chinese.

## 57. Review: marking ZCZC and NNNN, also damaged
- A checkbox in the Review text options, **mark ZCZC / NNNN** (kept in the browser as `nx-zap`, like "show reversal candidates"), marks in the message text the four markers of a message: `ZCZC`, `NNNN` and what they read as in the figures shift, `+:+:` and `,,,,`. It is for the manual repair of garbled messages: the marker is often inside other garbled text, not on a line of its own, and its neighbourhood tells which shift and which lines to look at.
- `web/markers.js` (`NX.findMarkers`, a pure function) looks at every window of four characters. It is a hit (green block) when at least three characters are the right one and the fourth is the right one, an unreadable mark (`~`, `*`) or any other character, a blank too, because a damaged letter can be received as the space code (`ZCZC`, `ZC~C`, `7CZC`, `ZCLC`, `NNNE`, `ZC C`). Two right characters are never a hit, so `~~ZC` is not. Where hits overlap, the one with fewer wrong characters wins, then the earlier one (so the exact `NNNN` in `ANNNN` wins over the damaged `ANNN`).
- `markMarkers` in `log.js` wraps the hits in `mark.zhit` after the text is drawn, the way `markWords` does the keywords; it leaves the quality prefix, reversal candidates, repaired words and the operator's revisions alone. Nothing in the message or the database changes, the selection and the reverse box work as before, and the scan runs only while the box is checked.
- There is one level, not two. The first version had a strong and a weak style on the idea that three-of-four hits would be noisy. Over the 78 cases of the eval corpus there were 334 exact or unreadable-completed hits and 17 with one wrong character, and nearly all of the 17 are real damaged markers (`ZCSC`, `ZCAC~`, `ZCZN`, `NNNIV`), since `ZCZC` and `NNNN` do not occur in ordinary text; and with no automatic replacement nothing depends on the confidence. Letting a blank count as the wrong character added no hits on that corpus. `internal/server/markers_test.go` checks the scan with node (skipped where node is not installed), including the three examples of the user who asked for it.
- Not done: moving between the hits (next/previous), a count in the header, and looking for the markers in the Chinese (`cor`) view differently.

## 58. The Timeline tab and the priority list
- A tab of nine rows, one for each 10-minute transmission slot (UTC), the oldest at the top. The server builds the rows from eight slots back to eight ahead of the slot of now (twelve hours each way since section 60) (`GET /api/timeline`, `internal/timeline`), and the tab shows nine of them: the window is moved by dragging the contents (pointer, wheel, arrow keys, or the back / now / ahead buttons) and rests on a whole row. Dragged down fully it shows the last eight slots and now, dragged up fully now and the next eight; it starts in the middle (four back, four ahead). The tab reloads every 15 seconds and when the station list changes.
- **Past rows** (up to and including the current slot) list the stations of the messages that began in the slot, with how many: `Portsmouth (x5)`; most messages first. A message counts for the slot its first line was received in; fragments are not counted; a message that was not identified is `unidentified`. Two stations of the same name in one row (a site on 490 and on 518 kHz) get their frequency added.
- **Upcoming rows** (the current slot and later) list the stations that are on the priority list and have one of their six daily start times in the slot: `Den Helder (55°)`, the bearing from the receiver. Without the receiver's position, or for a viewer who may not know it (the rule of the distance and bearing columns of the station list, `withDist`), the name stands alone. The current row shows both, decoded stations first, then `due:`.
- **The priority list** is kept on the server, so that every browser sees the same one: `navtexd_priority.json` in the data folder, by the station's key (the key of the selective-logging file, `catalog.logKey`), so it survives a change of the table; keys of stations that are no longer in the table are kept. It is the **Pri** column of the Stations tab (`PUT /api/stations/{id}/priority`, administrator only; the others see the boxes ticked but cannot change them). The change is published like other station-table changes, so open Timeline tabs update.
- The text of a row wraps (13px, one size smaller than the page): the stations are kept whole and break between them, the decoded stations and the stations due are paragraphs of their own, and in a full-height column a row has room for four or more lines. A row whose text is longer than its room is cut off with a mark (⋯) at its bottom edge, and the whole text is its tooltip.
- **Filters.** Two groups of check boxes at the top of the tab, one above the other for a narrow column (the name and the boxes, which wrap, and under them the ALL and CLEAR buttons), like the ones of the log filter: **Channel** (the decoding channels 1 to 4) and **Frequency** (518, 490, 486, 424, 4209.5 kHz). They act on everything drawn, past and upcoming, and on the rows as loaded, so a change shows at once without a new request. They are kept in the browser (`nx-tl-rcv`, `nx-tl-freq`); the note says "filters on" while one is not complete. Nothing checked shows nothing (the group gets the orange outline of the log filter). A **decoded** entry carries its parts, `src: [{ch, f, n}]`, one for each channel and frequency it was received on, and the tab adds up the parts that pass (`Portsmouth (x5)` becomes `(x2)`; a station with no part left is not listed). A station that is **due** passes when its frequency (`f`) is checked; the channel filter does not touch the upcoming stations (December 2026: once any channel was unchecked, it used to keep a due station only when a checked, running channel was tuned to its frequency, so unchecking any channel hid every station on a frequency that no checked channel receives, which is not what a filter of past reception should do).
- **Slot letter.** Each row shows the letter of its slot under the time, large: the 24 slots of four hours are A (00:00) to X (03:50) and the same again from 04:00, 08:00 and so on; the stations whose B1 letter it is start in it. `timeline.Letter`, in the row as `letter`. The minutes from now stay beside it.
- Not done, to see how it feels first: local time next to UTC, a click on a row that opens its messages in the Log, the sun at the station (the Ephemeris tab has it), several priority lists, rows of another length.

## 59. Stability after v0.12: the record queue, whole-file saves, channel lifecycle

From a code review after the v0.12 release.

- **Record queue** (`internal/app/records.go`). The decoding goroutine of a channel only converts a finished message or fragment (`toStore`: the wall times need the engine's clock, the comment is the one of the moment) and queues it. One goroutine for all channels then identifies (`Enrich`), corrects, filters (fragment words, selective logging), stores, logs, calls the `Record` hook and the channel comparison, in the order the records were finished. Before, all of that ran on the decoding goroutine: the database has one write connection, and a long write (Identify again, Read the Chinese messages again, an import that replaces the log) held every channel's decoding for its length. Measured: an `Add` waited 1.0 s behind a 20 000-record update; a radio input buffers about 0.3 s at 192 kHz (1.3 s at 48 kHz), so samples were lost. The queue's goroutine runs only while there is work (none is left after Stop). A record whose processing panics is logged and skipped, the queue goes on. When a channel stops, it flushes the queue before it reports stopped, so its records are in the database by then (the "stop: ... records stored" line counts them). A queue of 200 or more is reported once in the System Log. Checked on the 19 clips of the corpus through a Runner: the stored records are identical to before; with a 1.5 s delay added to each record's processing, decoding a clip took 2.2 s instead of up to 11 s.
- **Whole-file saves** (`internal/atomicfile`): settings, lists, the overlay, presets, the scheduler, display defaults, the radio list and a recording's sidecar are written to a temporary file, flushed and renamed over the old one; `Runner.Save` is serialised. A crash while saving `settings.json` used to leave a truncated file that stopped the next start.
- **Channel lifecycle.** A setting changed while a channel opens its input is applied when it runs (`run`, after `up`); stopping a channel waits at most 10 s (`stopWait`) and then goes on with a warning; the Windows audio input does its device work under its lock, so `Close` from the stopping goroutine never meets a `Read` halfway.

## 60. Timeline: twelve hours each way, the frequency of a station, how open its path is likely to be

- **Range.** The rows reach twelve hours back and twelve ahead (`timeline.Span` = 72, 145 rows). The window of nine rows starts at four slots back, now and four ahead; *back* and *ahead* move it a page (nine slots), *now* returns, Home and End go to the ends, and a long move happens at once rather than smoothly. The row label gives the time from now in hours and minutes (`+2 h 10`). The rows follow the height of the view through a `ResizeObserver` (the filters wrapping onto more lines, a tile, the window); before, only a window resize refitted them, and nine rows could leave the last one cut off. Zoom and collapsing the hours of daylight are not done.
- **Frequency.** Each station has a dot in the colour of its frequency, the same as the dot by its Frequency check box: 518 blue, 490 green, 486 red, 424 purple, 4209.5 orange (`--fq-*` in app.css, lighter in the dark theme). A station that is due carries its frequency (`f`); a decoded entry takes the frequency of its parts when they are all on one (an unidentified entry may mix them and then has no dot).
- **Path marks** (`internal/timeline/path.go`, `timeline.Judge`). For a station that is due, three bars say how open the path from the receiver is likely to be in the middle of the slot: likely, possible or unlikely, from where it is dark along the great circle (`geo.Intermediate`, `astro.Elevation`). Within 400 km the ground wave carries it at any hour (likely), within 800 km at least by day (possible). Beyond, the sun is looked at in nine points from 10 % to 90 % of the way (where the hops meet the ionosphere); a point is dark with the sun 10° or more below the horizon (the D layer that absorbs medium-wave skywave by day goes some time after sunset). All nine dark: likely; at least half dark with the sun below the horizon at the points nearest both ends (the first and the last hop): possible; otherwise unlikely. The tooltip gives the reason, the distance, and the sun at the receiver, half way and at the station. Example, Norfolk (Virginia) to Den Helder in December: likely from 23:00 to 07:00 UTC, possible from 21:30 and until 08:30, unlikely by day. It is a guide from darkness only: geomagnetic storms, static and the station's power are not in it. Like the bearing, it needs the receiver's position and is not sent to a viewer who may not know it.
- Considered and not done: learning from the log (the operator's site and antennas change, and reception is not always logged); space weather (the NOAA planetary K index and its three-day forecast could downgrade high-latitude paths during storms).

## 61. Update notice and one-click upgrade, signed releases

- **Check.** `internal/update` asks `api.github.com/repos/danclementi/navtexd/releases/latest` (drafts and pre-releases
  are never offered) three minutes after start and then when a day has passed, while `update.check` is on (a live
  option, default on); **Check now** asks at once whatever the option. A failure is shown in the box, never as a
  warning. Versions compare by number (`0.13` > `0.12`, `0.12.1` > `0.12`). A newer release is logged once and sent to
  administrators as an `update` event; `GET /api/update` gives the state. Everything here is admin-only.
- **Packages.** `navtexd-v<V>-windows.zip`, `-linux-amd64.tar.gz`, `-linux-arm64.tar.gz`, `-linux-armv7.tar.gz` (chosen by
  GOOS/GOARCH/GOARM). The program (`navtexd.exe` / `navtexd`) may be at the top or in a folder. Only the program is
  replaced; the station table and help are built in.
- **Signature.** Every release carries `SHA256SUMS-v<V>.txt` and `SHA256SUMS-v<V>.txt.sig`, the base64 ed25519 signature
  of the sums file made with `navtexsign sign -key FILE SHA256SUMS-v<V>.txt`. The public key is `update.PublicKey`
  (made by `navtexsign keygen`); the private key stays with the maintainer, outside the repository. Install refuses a
  release without a valid signature or whose package does not match its checksum. `navtexsign verify` checks a release
  by hand. A build without the key shows the notice but cannot install.
- **Install** (`POST /api/update/install`, runs in the background, progress in `update` events): download and check;
  copy the top-level `.json` and `.txt` files of the data folder to `backups/before-upgrade-from-v<old>-<time>/` and the
  database to `backups/messages-before-upgrade-from-v<old>-<time>.db` (two kept); write `<exe>.new`, rename the running
  program to `<exe>.old` (a running program can be renamed on Windows too), rename the new one into place, note the old
  version in `<exe>.old.version`. Any failure before the swap changes nothing. Install needs the program's folder to be
  writable; otherwise the box says why.
- **Restart.** The server calls `Restart`: main stops as on Ctrl-C (channels, store, data-folder lock, browsers told
  "navtexd is restarting as v<V>") and its first-registered deferred function starts the program again with the same
  arguments: `exec` in place on Linux/macOS (same process id, so systemd notices nothing). Windows has no exec: the old
  process starts the new one in the same console and **waits for it**, then ends with its exit code. (v0.13 as first
  published ended at once; the shell that had started it, Command Prompt or PowerShell, then took the console back, so
  Ctrl-C and typed commands went to the shell and the new navtexd could only be stopped in Task Manager.) The waiting
  process has already released the data folder, the database and the web port; it catches Ctrl-C, Ctrl-Break and close
  (doing nothing: a Go program on Windows that merely ignores Ctrl-C is ended by it) and ends when the new one has. It
  runs from `<exe>.old`, which Windows will not delete while it runs, so the next upgrade renames a kept program it cannot
  delete to `<exe>.old-<time>`, and `update.Leftovers` removes such files (and an unfinished `<exe>.new`) at a later start. The program path is taken at startup, because after the rename the system reports `<exe>.old`.
  `NAVTEXD_RESTARTED` keeps it from opening another browser tab. A page whose reconnect `hello` carries another version
  reloads itself.
- **Going back** (`POST /api/update/rollback`, or `navtexd -rollback` when the new version does not start): restore the
  settings saved when the old version was upgraded (a newer settings file may hold options the old one refuses), swap the
  program files (the newer one is kept as `.old`, so it can be installed again) and restart. The message log is not
  restored. `-rollback` refuses while navtexd holds the data folder.
- **Making a release:** build the four packages with the names above; `sha256sum navtexd-v<V>-* > SHA256SUMS-v<V>.txt`
  (or `Get-FileHash` on Windows, same two-column format); `navtexsign sign -key <private key file> SHA256SUMS-v<V>.txt`;
  `navtexsign verify SHA256SUMS-v<V>.txt` (checks the signature against the built-in key and every listed package that
  is present); publish a GitHub release tagged `v<V>` (not a draft or pre-release) with the packages, the sums file and
  the `.sig`. The release text is shown as "what's new". Raise `server.Version` before building.
- **Not done:** counting installations (no simple mechanism without collecting data); a Windows service or installer.

## 62. Report order (`report.sort`)

- One server option (live), set on Options › Display with up to seven rows of two selects: a key (Frequency, NAVAREA, B1,
  Date/Time, Channel, Station, Comment, or none) and what separates its groups (column heading, blank line, nothing). A key can be
  chosen once; empty rows close up. Stored as text, `key:sep` levels joined by commas; `""` means the default
  `frequency:heading,channel:blank,time:none` (the order reports always had) and `none` means time order with one heading.
  `config.ParseReportSort` reads and validates it.
- Sorting (`sortReport`): level by level; frequency in the order 518, 490, 486, 424, 4209.5 kHz, then others ascending;
  NAVAREA and B1 unknown last; channel by number; station by name and country, unidentified last; comment by its text,
  case and surrounding spaces ignored, none last. Records still level are in
  time order, then by ID. `POST /api/report/list` and `/api/report/text` (summary and RAW LOG) use the same order; the list
  also returns `order` ("Frequency › Channel › Date/Time"), which the Report tab shows above the table with a link to the
  option for administrators.
- Separators: the summary starts with the column heading. Between two records, the first level whose value changes starts a
  new group, and so does every level after it, so the strongest separator among those levels is used. With the default this
  is exactly the old layout (heading at a new frequency, blank line at a new channel).
- Named orders (`reportorders.go`), like the Layout menu: the built-in "Standard" (the default, cannot be replaced or
  deleted) and up to 30 orders saved by administrators in `navtexd_report_orders.json` in the data folder (name up to 40
  characters, case-insensitive, unique; the sort is validated). `GET /api/report/orders` gives `builtin`, `saved` and the
  `current` report.sort; `PUT /api/report/orders {name, sort}` saves or replaces; `POST /api/report/orders/delete {name}`.
  The menu (`NX.reportOrderMenu`) is above the selects on Options › Display and next to the order note in the Report tab
  (administrators only): it shows the named order whose sort is in use, or "not saved"; choosing one sets report.sort
  through `PUT /api/settings`; "Save this order as…" names the order in use; "Delete a saved order…" leaves the order in
  use unchanged.

## 63. Cutting a record in two

- Fading can join two transmissions into one record: one station fading out while another, often with the same B1 on the
  same frequency, comes up (0x497F: Moisie's forecast, then Santa Marta's coastal warning from the middle of a line).
- **Review:** CUT… (administrators, records of two lines or more) opens a dialog with the received lines exactly as stored
  (no revisions, no autocorrection, so that a position is a position in the received text), each with its time and quality.
  A click (`caretPositionFromPoint` / `caretRangeFromPoint`) or the arrow keys place the cut mark; a preview names the end of
  part 1, the start of part 2 and its time. A suggestion is placed where one is found: before a ZCZC that is not the first
  line, else after the longest run of two or more lines below 5 % quality followed by a line of 10 % or more.
- **`POST /api/messages/{id}/cut {v, line, col}`** (`cut.go`): col counts characters. `cutRecord` splits the line;
  part 2 starts at the line's time plus 70 ms per character (one NAVTEX character), which is also where part 1 ends. Blank
  lines at the ends of a part go. Part 1 keeps B1, B2, serial and the repaired start of a message or incomplete record
  (message if its last line is NNNN, else incomplete); a fragment gives fragments. Part 2 is a fragment, or a message or
  incomplete record with the header of its first line when that starts with ZCZC. Quality: the lines' quality weighted by
  their visible characters. The comment, channel and decoding channel are kept; the operator's B1 / NAVAREA lock and chosen
  station are not. Revisions follow their line (offsets moved); one the cut goes through is dropped and the log says so.
  Each part is then identified (`Catalog.Enrich`: a fragment gets no station, as when received) and autocorrected. Both
  parts are kept (the short-fragment rule and selective logging do not apply).
- **Store** (`Store.Cut`): one transaction and one batch of kind `cut`; the record leaves the table (kept whole in
  `edit_history`, so it is not in the trash) and the parts are added with new numbers, each with an `edit_history` row of
  empty data. Undo (`UndoAction`, which also returns the numbers it removed) deletes the parts wherever they are (log or
  trash, with any history of later edits of them) and puts the record back with its number; later actions on the parts are
  higher on the stack and are undone first. Old cut batches are purged with the edits (`TrashKeep`).
- The Review then shows part 1 (part 2 is next); when a selection is being read, the parts take the record's place in it,
  and Undo takes them out again.

## 64. Back to letters after a fade, or at the second figure mark (soft framing)

- The soft lock holds on through a fade or a burst of noise. When the LTRS that ends a number is lost in it, the old
  shift stays and the rest of the message prints in figures (`#-+-4$97' .-5348-)',` for HAZARDOUS MATERIALS,
  `clip_20261128T040600Z_ch3_518000Hz`). YaND and JNX do not show this, because they return to letters at every resync.
- Two rules in the combiner (`internal/softlock/combine.go`), on every channel:
  - **fade:** two unreadable characters in a row (`~` or the conflict `@`) return to the letters shift (`fadeUnshift`);
  - **marks:** the second figure mark (D F G H J received in the figures shift, section 56) since the last shift code
    returns to letters, and that character already prints as its letter (`markUnshift`). The first one still prints as
    its mark.
- Measured with `navtexeval -offsets 0,25,50` over the 70 cases: vocabulary words 7218 to 7312, complete messages 369 to
  372; 29 cases better, none worse. Every lost position, date-time group and NR number was looked at: none was real (they
  were in noise, or a word now stands against the number). The stricter versions cut real numbers in noise: a reset at
  a single `~` (`28/00Z` became letters), at the first mark (`281!33 UTC` became `281FEE UTC`). Three marks gained fewer
  words than two.
- `softlock.Params.KeepShift` turns both off: the reference decoder (the Python notebook) keeps the shift, and the
  reference test (`TestMatchesReferenceLock`) sets it. The hard framing is unchanged.
- The figure marks still matter: a stretch shorter than two marks, or one ended before the next fade, stays in figures,
  and the reverse box restores it as before.

## 65. Timing jumps between messages (`receiver.demod.timing_jumps`)

- A Japanese station on 518 kHz (`clip_20261207T204933Z_ch2_518000Hz`) starts each message with new bit timing. GA83
  follows GA85 after a few seconds of steady carrier; its timing is about a quarter of a bit from GA85's and slides by
  more within a second and a half. The tracker (`internal/fsk/demod.go`: 1 s blocks, gain 0.4) needs several seconds to
  follow, so the header was lost (`OKOUQZF~Y=!~@100 UTC DEC 26` for `ZCZC GA83` / `072100 UTC DEC 26`). YaND and JNX
  resynchronise within a fraction of a second and print it.
- 25-symbol timing blocks decode the header; they were mixed over the corpus as a global setting (the JNX handoff:
  `timing_block_symbols=50` 20 better / 18 worse), as was a higher gain.
- **Two resolutions.** Each block is also read in quarters. A quarter is a jump when its own timing is more than 0.1
  symbol from the tracker's and its confidence is at least 0.03 (the block needs `timing_confidence`, 0.015). A jump
  that agrees within 0.075 symbol with a neighbouring quarter that is also a jump (the previous block's last quarter
  counts) is decoded with its own timing. When the block's last quarter is one, the tracker takes it at once. A lone
  quarter in noise moves nothing; everything else is the tracker as before.
- **Measured** with `navtexeval` (70 cases), two sets of three starts against the code without it: 0/25/50 ms words
  7312 to 7332, complete messages 372 to 375, unreadable 17581 to 17331; 75/100/125 ms words 7303 to 7325, messages 370
  to 371, unreadable 17749 to 17676. GA83's header is recovered from all six starts. Per-case verdicts are mostly noise
  here: the same code started 5 ms later gives 13 better / 12 worse, words +-10, messages +-1, unreadable +-34 for
  three starts; the totals move the same way in both sets, well beyond that. Thresholds 0.1 / 0.125 / 0.15 symbol gave
  much the same totals.
- `receiver.demod.timing_jumps=false` gives the old decoding exactly (70 same).

## 66. Per-tone noncoherent detection of the bits (`receiver.demod.bit_metric`)

- **Before:** each symbol's soft value was the discriminator's frequency, the angle of the sum of `y[n]*conj(y[n-1])`
  over the symbol, in Hz. It ignores amplitude, so a symbol in a fade or in noise gets a full-size, random value, and
  below roughly 10 dB SNR the phase noise flips bits. The mark/space tone bands (section on timing) fed only the timing.
- **Now (default, `bit_metric` 0):** the textbook noncoherent FSK receiver. The narrow output is kept as two copies moved
  by -ShiftHz/2 (mark at 0 Hz) and +ShiftHz/2 (space at 0 Hz) (`mbuf`, `sbuf`, same indices as `zbuf`). For each symbol
  window the complex samples of each copy are summed (integrate-and-dump at each tone: the wanted tone adds up, the
  other turns 1.7 times and largely cancels, so a ~100 Hz filter per tone); M and S are the sizes of the sums. Each is
  divided by its own tone's average strength, updated (0.04 per symbol) only on locked symbols where that tone is the
  stronger one, so selective fading of one tone does not bias the bits (automatic threshold correction). Soft =
  ShiftHz/2 x (M/avgM - S/avgS), clipped to +-1.5 x ShiftHz/2: about +-85 for a clean symbol, near 0 for a faded or
  noisy one, which the repetition combining then weights accordingly.
- **Carrier tracking** reads `Symbol.Freq`, the discriminator frequency, which is still computed for every symbol: the
  tracker needs Hz, and per-tone soft values are symmetric by construction. (The first experiments fed the tracker the
  new soft values, which froze it; with `Freq` the corpus results improved further.)
- **Measured** (navtexeval, 70 cases, against 0.13.1 + sections 64-65):
  - starts 0/25/50 ms: words 7332 to 7797, complete messages 375 to 389, unreadable 17331 to 14452; 36 better, 7
    worse (the worse ones: unreadable rising on clips without readable text);
  - starts 75/100/125 ms: words 7325 to 7792, messages 371 to 389, unreadable 17676 to 14217; 39 better, 7 worse.
  - Noise floor for three starts: words +-10, messages +-1, unreadable +-34.
- **Synthetic** (the real demodulator, continuous-phase FSK, every bit sent twice as in SITOR-B, errors after the two
  soft values are added): white noise 8 dB Eb/N0, 0.74 % to 0.23 %; 10 dB, 0.065 % to 0.014 % (about 1 dB; the raw rate
  follows 0.5*exp(-Eb/2N0), the theory for this detector); mark 3 / 6 / 10 dB weaker than space, 3.4 / 9.7 / 17.7 % to
  0.82 / 3.1 / 6.8 % (the per-tone averages halve these compared with plain M - S scaling); Rayleigh fading 0.5 Hz,
  flat or each tone on its own, better in every case (selective at 20 dB: 0.48 % to 0.043 %). More sensitive to a
  mistuned carrier, but still better at 20 Hz off and equal on single bits at 30 Hz.
- **Tuning** (corpus): average rate 0.02-0.08 flat; clip 1.0 trades unreadable characters for messages, 2.5 is never
  reached; integrating 80-90 % of the symbol is clearly worse; channel_cutoff_hz 120 worse, 200-250 trade words and
  messages for fewer unreadable; the existing 140 Hz tone-band filters followed by the sum reject a carrier between
  the tones far better (interference_test without notch: 24 of 24 messages against 9) but are about 3 symbols long and
  lose words everywhere else; with the notch on that interferer the sum is best. So the plain sum, with the notch for
  such interferers.
- `bit_metric = -1` gives the old decoding exactly (70 same); the tests against the Python reference set it. Live
  option (no restart).


## 67. MCP server for AI assistants, stage 1: read tools (`/mcp`)

Design and later stages: `docs/MCP_DESIGN.md`. Help page: `web/docs/assistants.html`.

- **Code** in `internal/server`: `mcp.go` (the SDK server, the `/mcp` handler, token check, per-token call limit, the
  instructions text), `mcptools.go` (the read tools), `mcptokens.go` (token file and the admin API). The official Go SDK
  `github.com/modelcontextprotocol/go-sdk` v1.7.0 (needs Go 1.25+; we build with 1.26), vendored.
- **Transport**: streamable HTTP, stateless, JSON answers (no SSE stream, no sessions). `/mcp` is registered for GET,
  POST and DELETE on both listeners; it answers only when `server.mcp_enabled` is on, and on the tunnel listener only
  when `server.mcp_tunnel` is on too, else 404 as if it did not exist. The SDK's localhost protection is off (cloudflared
  delivers tunnel requests on 127.0.0.1 with the public host name); the tokens protect instead, with Go's
  `CrossOriginProtection` against browser pages posting to it. The browser rules (local network = admin, tunnel =
  viewer) do not apply to `/mcp`.
- **Tokens** (`navtexd_mcp_tokens.json` in the data folder, mode 0600): `nxd_` + 30 random bytes in base32. The file keeps
  id, name (1-40 characters, unique ignoring case), SHA-256 of the token, scopes (`read`, `write`, `stations`; every
  token reads), made, last used (saved at most once a minute), optional expiry, origin. A file that cannot be read
  accepts no token and is never replaced by an empty list. Admin API: `GET/POST /api/mcp/tokens`,
  `DELETE /api/mcp/tokens/{id}`; the token is returned once by the POST. Made and revoked tokens go to the system log.
- **Limit**: `server.mcp_rate_calls` (60) tool calls per minute per token (token bucket); beyond it the call returns an
  error that says so. Live options (`server.mcp_` in liveFields).
- **Tools** (all `read`, annotated read-only, idempotent, closed-world): filter_presets, log_search, log_get, log_stats,
  stations_find, schedule_at, status, receiver_info, resolve_time, report_orders, report_build. A preset is turned into
  the Log's query exactly as log.js does (`presetValues`, the same as `stamp()`/`params()`), then fields given override
  it, then `logFilterZ` resolves relative times at call time. Distances are shown (the token is the administrator's
  grant). Errors are tool results (`isError`) with a sentence the assistant can act on.
- **Store filter**: `store.Filter` gained `B2s`, `Serial` and `StationIDs`, in SQL and in `match`, so paging and totals
  stay exact.
- **Report**: `reportText` was split into the handler and `reportTextFor(ids, sort, info, comments, dist)`;
  `reportRecordsBy` takes the sort spec. report_build gives the same bytes as the Report tab (checked on a live server).
- **Options page**: *Options › Assistants* shows the three `server.mcp_*` options (grouped there by `gkey`) and the token
  manager (`assistants.js`): name, scopes, expiry, Make token; the new token appears in a box that is always there (no
  layout shift) with Copy, and stays shown when the Options tab is rebuilt until the page is reloaded.
- **Tests**: `mcp_test.go` connects the SDK client over HTTP: disabled 404, no or wrong token 401, tokens only from the
  local network, tunnel switch, the 11 tools, presets by number and name with overrides, B2/serial filters, grouping,
  time resolution, report, rate limit, revocation; the token file (scopes ordered, expiry, unreadable file).

## 68. Input watchdog: reopening a stalled input (`input.watchdog_reopen`)

- When a live input delivers **no samples at all** for `input.watchdog_s`, and `input.watchdog_reopen` is on (default),
  the watchdog closes the input and the channel opens it again, without stopping the channel (a radio that stopped
  sending after a reboot or a network fault, a frozen USB or virtual audio path). Constant samples (a muted device) are
  still only reported: the device is delivering, reopening it would not help.
- **How a stuck read is unblocked:** `Runner.run` opens the source with a context of its own (`sctx`); every live source
  returns from a waiting read when that context ends. The watchdog cancels it, the read loop ends without an error
  (the state says "the input stalled: opening it again"), and the chain's loop in `startChain` starts `run` again after
  `reopenDelay`: 2 s the first time, then 15 s, 30 s, 1 min, 2 min and every 5 min while nothing comes (a failed open
  counts too, so a radio that is off at night is not called every few seconds). The count returns to 0 as soon as
  changing samples arrive ("samples are arriving again after reopening it").
- An input whose read does not return even then (standard input on a silent pipe) is reported once after 10 s as an
  error ("cannot be reopened; restart the program").
- **Shared inputs:** only the channel that owns the input reopens it. The owner's `restarts` count (formerly `panics`,
  now counting every start by itself) tells the channels that share it that it is starting again; they wait, without a
  time limit, until the owner offers its input again (`waitOwnerInput`) and then start again too.
- Tests: `reopen_test.go` (stall, a failed reopening, recovery, the log lines; option off; a shared input), with -race.

## 69. Review: toolbar and right-click menu

- The Review header (tab and pop-up, the same `#rv-body`) uses the Log's icon buttons (`.tb`): *earlier*, *later* | *undo*,
  *delete*, *cut…* | *copy*, *to report* | *view*, *more*, then the position text, and *close* in the pop-up. The text comes
  after the buttons, so a longer text never moves them; *copy* and *to report* are disabled (not hidden) at the end of the
  list. Below 1000 px only the icons are shown.
- *view* opens a panel with the display settings that used to stand beside the reverse box (show autocorrections, reversal
  candidates, mark ZCZC / NNNN, reverse all text) and *advance on removal* (was in the header); the check boxes keep their
  ids and handlers. The reverse box now has the full width. *Copy all* became a menu item ("Copy text with time stamps").
- The right-click menu (`rvMenu` in log.js; also the Menu key and *more*) lists everything that can be done with the record:
  steps, copying (selection, text, one paragraph, with time stamps, record number), add to report, accept the reversal in
  the box or all candidates, put back all received text, the identification (Why? as a tick item, identify again, the
  three best candidates, keep unidentified, focus B1 / NAVAREA, comment or the station list), cut, undo, delete, the view
  settings as tick items, and close. Items an operator may not use are shown disabled with the reason. Right-click in a
  field, or Shift + right-click, gives the browser's menu.
- The menu element is the Log's (`ctx`, rendering split into `ctxRender`, which also draws tick items); it is moved into the
  pop-up while the pop-up is open (a modal dialog is drawn above everything outside it) and back to the body for the list.

## 70. Inverted polarity in the log

- With `decoder.polarity` on auto the decoder locks either way round; a lock with `Pol = -1` (mark = the lower tone) means
  the text was decoded inverted. The engine passes each lock's polarity to the segmenter (`Segmenter.SetInverted`), which
  keeps a flag per buffered character next to its time; a line is marked (`segment.Line.Inv`, stored as `store.Line.Inv`,
  JSON `inv`) when any of its characters was decoded inverted. An empty line takes the state of the moment, so a message
  decoded inverted throughout has every line marked. Lines cut in two (Cut) keep their flag.
- No schema change: the flag is in the record's JSON (bodies.data). `Record.InvertedLines()` counts the lines; the list
  form of a record has `inv` (that count); the filter `inv=1` (`store.Filter.Inverted`) selects records with such a line,
  in SQL with `json_each` over the lines (the query then joins bodies, as for a text search) and in `match`. Presets keep
  it (`inv`), the assistants have it (log_search `inverted`, the row's `inverted_lines`, log_get
  `inverted_line_numbers`).
- UI: Log column *Pol* (`inv`), a badge *inverted* by the frequency in the Review with the count in its tooltip, the time
  stamps of those lines coloured in the text (`.ln.inv .pfx`), and *Inverted polarity* in the filter dialog.
- Older records carry no flag (the polarity was not recorded).
- Checked end to end with a clip whose I/Q was conjugated (spectrum mirrored): the decoder locked at pol=-1 and every line
  of both messages was marked; the same clip unmirrored marks nothing.

## 71. Message text colours: presets and a background colour

- `msgcolors.js` (replaces the text-colour swatch in app.js): an *Aa* button at the end of the ticker (drawn in the
  current pair) opens a panel with five presets (Teletype, the default and the look navtexd always had; Amber; Night blue;
  Paper; Daylight), a text and a background colour picker, the WCAG contrast of the pair (warning below 4.5:1), a sample
  with every kind of mark, and a reset. Kept per browser in localStorage (`nx-msgscheme`, `nx-msgcolor` as before,
  `nx-msgbg`; nothing is stored for the default), so the Options "Defaults for new browsers" carry it. A colour picked
  before there were presets is read as a custom pair. The pair does not follow the page's light or dark mode.
- The pair drives `--msg-ink` and `--msg-bg`, which every message-text area already used (ticker, current text, Log
  pane, Review, report text, report editor, reverse box).
- The marks get variables of their own, set from the pair: `--msg-cand` (reversal candidates and accepted reversals,
  solid, with the background colour as text), `--msg-inv` (time stamps of inverted lines), `--msg-kw` (keyword tint),
  `--msg-zap` / `--msg-zapbg` (ZCZC / NNNN ring and tint). Autocorrected words stay in reverse video. `derive()` works in
  OKLCH: each mark takes a hue turned from the text's hue (a grey text counts as green: 145°) by 150° (candidates), 60°
  (inverted), 100° (keywords) and 250° (ZCZC), at the text's lightness moved toward the middle as far as the mark keeps
  5:1 against the background, chroma 0.17 reduced into sRGB; the tints take as much of their hue as keeps the text on
  them at 4.5:1 (15 to 40 %). Shapes keep them apart too: solid box, tinted box, ring, coloured time stamp.
- Teletype keeps its old mark colours exactly (yellow keywords, green ZCZC ring, amber inverted stamps, candidates as the
  text's HSL hue turned 150°); its keyword tint is 3.3:1, as before. The derived presets give, against what each mark sits
  on: text 10.9 to 18.9:1, candidates about 5:1, keywords 6.2 to 10.5:1, ZCZC 7.1 to 12.1:1, inverted stamps about 5.4:1.
- Drop-down panels (`NX.floatPanel` in app.js): the colours panel and the Review's *view* panel are drawn with fixed
  position on the page itself (in the open pop-up when there is one), below the button or above it where there is no
  room, kept inside the window, so that a tile, pane or tab that clips its content (`overflow: hidden`) cannot hide them;
  before this the colours panel did not appear when its button was at the bottom of a short tile. A window resize, or a
  scroll outside the panel, closes it (except the scroll that moving the panel itself causes, `NX.floatOpened`).
- **Font of the message text** (same panel, `nx-msgfont`): the system monospace stack (`--mono`, the default), DejaVu Sans
  Mono built in (`web/fonts/DejaVuSansMono.woff2`, 145 KB, regular only; `@font-face` family "NX DejaVu Sans Mono" with
  `local("DejaVu Sans Mono")` first, so an installed copy is used), or a monospaced font found on this computer: a list of
  26 known names, kept where text in the font measures differently from the browser's fallbacks (canvas; browsers do not
  list installed fonts without a permission prompt). A stored font that is no longer there stays selectable, marked
  "(not found)", and the browser falls back. It drives `--msg-font`, which the message-text areas use instead of `--mono`.
  `.woff2` is served as `font/woff2` (`mime.AddExtensionType`: Go's own table lacks it).
- **Only a plausible inversion is marked** (`segment.plausibleInversion`, when a record is emitted): the marks are kept
  only when at least half of the record's characters (spaces not counted) were decoded inverted. A station does not
  change its polarity mid-message, nor does a receiver by itself; a short inverted stretch inside a message decoded the
  right way round is a weak signal briefly framed the wrong way (record 0x4EFB: 22 of 96 lines marked, at most 9 % of
  the characters, all junk). Checked: the corpus run from 0 ms gives no inverted lock at all (252 locks, all pol +1);
  the corpus with the spectrum mirrored (each case retuned to the mirrored channel) locks pol -1 throughout, with the
  same lengths, unreadable rates and vocabulary words as the plain run, and a mirrored clip marks every line; the plain
  clip marks none. On that corpus, `decoder.polarity` normal against auto gives the same words and messages and about
  100 more unreadable characters per start (auto stays the default).
- Fix (section 68): the watchdog of a run now ends with that run (its own context, cancelled when `run` returns). Before,
  the old watchdog went on after the input had been reopened and, 10 s later, reported the reopened input as one that
  "does not answer and cannot be reopened" although it was working (seen with Remote Desktop taking the audio device
  away and giving it back). `reopen_test.go` now checks that this line does not appear.
- Log lines of a reopening: instead of the full "stop: …" and "start: …" lines (which made a short device hiccup look
  like the channel being stopped and started), a reopening logs "auto stop/restart initiated" and then
  "input reopened: <input>"; the "opening the input again" line is gone. Real starts and stops log as before.
- **Dead audio** (replaces "constant samples"): a block counts as dead when it holds at most 4 different sample values
  (`dead()` in watchdog.go). A virtual cable whose feeding program has stopped goes on delivering samples, but only
  silence with the lowest bit flickering: Muzychenko's VAC after SDR Console was stopped gave 0 and +-1/32768 only, at
  -97 dBFS (clip 20261220T193108Z), which the old exact-constant test took for live audio, so nothing was reported. Real
  noise takes many values however weak (a level threshold would misfire on a quiet 24-bit radio). Checked on the 64
  other clips in navtex-data (14,510 blocks of 16,384 samples, real and I/Q): no block is dead; in the VAC clip every
  block after the feeder stopped is. Dead audio is reported after `watchdog_s` ("the audio has been silent … the program
  or receiver feeding this input may have stopped"), not reopened (the input itself works), and "audio is arriving
  again" follows when the feeder comes back.

## 72. Monitor tab: hide the channel controls

- A small arrow button at the right end of the *In-progress message* heading hides `#chlines` (the per-channel control
  rows) or shows it again; hidden, the in-progress text grows into the space. Shown is the default; hidden is kept per
  browser (`nx-chlines` = "hidden"; prefs.js carries it into the defaults for new browsers). Two states only, no compact
  view: the thumbnail spectra, always on screen, already show each channel's lock, sync and data. Icons chevron-up and
  chevron-down (Tabler) added.
- **Every live input retries, not only a stalled one** (`canRetry`: `input.watchdog_reopen` on, an input of its own,
  not a file or standard input, which cannot be opened again). A channel whose live input stops by itself (a read
  error such as "the radio has stopped sending data" when the HPSDR server is restarted, or an unexpected end) is
  opened again after `reopenDelay`, as a stalled one is: the error is logged, then "auto stop/restart initiated" and,
  once open, "input reopened: …". An input that cannot be opened (at program start, or while its server restarts)
  is tried again too, the error saying "(trying again in N s)". A channel that shares the input follows its owner: it
  starts again when the owner's restart count changes, and a failed `openShared` is retried while the owner is
  retrying. Before, such a channel stopped for good (seen 2026-12-23: channel 1 on a Protocol 1 server, channels 2
  and 3 sharing it, all stopped when the server was restarted). Test: `TestFailedInputIsOpenedAgain` (fails to open
  at start, fails while reading, fails to open once more, then works; channel 2 shares it), with -race.
