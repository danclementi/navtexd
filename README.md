# navtexd — NAVTEX decoder with a browser interface

`navtexd` decodes NAVTEX maritime safety broadcasts (518 kHz English, 490 kHz local language, and also 486 kHz
(China), 424 kHz and 4209.5 kHz; 100 baud FSK, 170 Hz shift, CCIR 476 / SITOR-B) from an audio stream and presents the messages in a web interface that several people can
use at the same time. It is modelled on the Windows program YaND and keeps YaND's station-file format.

It is a single self-contained program written in pure Go (no cgo, no installer; the only library besides the standard one is the pure-Go SQLite driver).

> **Not for navigation.** NAVTEX reception here is experimental and error-prone. Never rely on this software for
> navigation, weather routing, collision avoidance, or any other safety-of-life decision. Use certified equipment and
> official sources.
>
> **Use at your own risk.** This software is provided "as is", without warranty of any kind, express or implied. The
> authors and contributors are not liable for any damage, loss, or consequence arising from its use. See the
> license (GNU GPL v3, sections 15 and 16) for the full terms.

## Features

- Streaming decoder: carrier search and tracking, symbol timing, SITOR-B framing, diversity combining of the two
  transmitted copies of every character, optional spelling correction of unreadable characters (the raw received text
  is always kept unchanged).
- Input from a sound card or virtual audio cable, a WAV file (real audio or I/Q), raw samples on stdin, or I/Q straight from an OpenHPSDR radio over the network (Protocol 1: Hermes, Hermes Lite, ANAN, Pavel Demin's Red Pitaya and QMtech images; Protocol 2 for radios that offer several receivers only through it, such as the HPSDR bridge of UberSDR — set `input.hpsdr.protocol` to 2). Receive only. An SDRplay RSP can also be used through SDRconnect's WebSocket API (SDRconnect, also its headless version, does the receiver; this program asks it for the I/Q stream, tunes it and decodes) — see `docs/SDRCONNECT_DESIGN.md`. An Airspy HF+ Discovery (or other Airspy) can be used through Airspy's SpyServer program, on this or another computer — see `docs/SPYSERVER_DESIGN.md`.
- The **Spectrum** tab (and the small spectrum in the header) draws the input spectrum together with a second,
  orange trace: the signal after the receiver's narrow channel filter, which is what the demodulator actually sees. If
  the carrier frequency or the filtering is wrong (easy to do with a broadband I/Q stream) the orange trace is flat or
  misses the signal. Switch it off with `meters.spectrum_show_channel`.
- A live input that stops delivering samples, or delivers the same value over and over, is reported in the System Log
  after `input.watchdog_s` seconds (default 10, 0 = off).
- Multi-client web interface: **Monitor**, **Spectrum**, **Log**, **Schedule**, **Signal**, **Report**,
  **Statistics**, **Ephemeris**, **Options**, **Database** and **System Log** tabs.
- The big spectrum can be zoomed (mouse wheel) and moved (drag); double-click shows the whole slice again. Administrators can drag
  beyond the received slice and the server then sends a slice centered there (`channel.view_offset_hz`, applied at once; double-click
  resets it). This changes only what is displayed: the receiver's window (carrier search, tracking) is always centered on the
  channel frequency minus the LO (`lo_below_hz`), and dragging the carrier marker (Auto off) moves only the carrier. The receiver
  decodes a carrier up to about 1800 Hz from the center of its window, so a manual carrier farther away is refused.
- Message log with filters (station, subject, text, distance), a reader pop-up, and de-duplication.
- A message whose `ZCZC` was damaged (`ZCZ~`, `CZC`, `~BR~ZCZ~` ...) is still recognized as a message start by its position and the
  identification group that follows; the repaired start is shown as `[ZCZC]` like other autocorrected words. In the reader pop-up the
  operator can give any record (also a fragment) a station from the list of stations scheduled at that time, or any station of the
  frequency; the identification is then marked `forced ID` when the message text does not support it.
- **Chinese text on 486 kHz.** The national NAVTEX service of China sends each GB 2312 character as three letters (the character's place in the
  94 x 94 table written in base 26, A = 0). On a 486 kHz channel the Log shows the decoded Chinese text (the "show autocorrections" box);
  the received letters are kept and shown when it is unticked. A lost or added letter is bridged where the text allows, and a unit that
  cannot be read shows as □. The Chinese stations are in the station table with Chinese keywords (UTF-8), and the identification reads the characters. The Review's **Copy text** gives the characters, ready to paste into a translator.
- **424 kHz (Japan).** The Japanese national service sends a different code (10-unit words, JIS X 0208 text with kanji, each word repeated five places later). The channel is decoded with its own framer and the text is shown in Japanese; full-width letters and digits are printed as ASCII so that ZCZC, the identification and NNNN are found as usual. This decoder is new and has only been tested on a few recordings.
- **Several tabs side by side.** On a screen wide enough (about 450 pixels per column: 900 for two columns, 1350 for three) the tabs can be shown in tiles (presets, your own layouts, stacks of tabs in a tile, drag to move tabs), the top bar becomes the Instruments tab, and the **Review** tab can sit beside the **Log**. A **Report text** tab shows the report as live, editable text, and a **Scheduler** (Options) sets the operator and channel comments at a time of day.
- **Log and Review.** The Log has movable, resizable columns (including bearing and score), multi-selection, a right-click menu and Identify again; the reader can review a selection record by record, and **Copy text** / **Copy all** put the message on the clipboard without or with the time stamps (Shift-click joins the lines).
- **Timeline.** A tab of 10-minute transmission slots, the oldest at the top, each with the letter of its slot (A at 00:00 to X at 03:50, every four hours): the past slots list the stations decoded in them (`Portsmouth (x5)`), the current and later slots the stations of your **priority list** (the Pri column of the Stations tab) that are due, with their bearing. Frequency check boxes filter the tab, Channel check boxes the decoded stations. The tab reaches twelve hours back and ahead, colours each station by its frequency, and marks each station that is due as likely, possible or unlikely to get through, from where it is dark along the path. The Review option **mark ZCZC / NNNN** highlights the message markers in the text, also when they are damaged, which helps when repairing a garbled message by hand. The letters that have no figure (D, F, G, H, J) keep a mark (`$ ! & # ;`) when they are received in the figures shift, so that the text can be reversed without loss.
- Station identification from a YaND-format station table (`navtexd_stations.txt` in the data folder; older versions called it `YAND_STATIONS.txt`, and such a file is moved to the new name at the first start, the old one kept as `YAND_STATIONS.old`), with distance and bearing from the
  operator position. The **Stations** tab lists the table with sortable, filterable columns and lets you edit the keywords of a station, delete a station (and restore it), add stations of your own, and export, import or restore the table; your changes are kept in `navtexd_user.json`, apart from the table that comes with the program.
- Two access roles: **admin** (direct connections from the local machine or private network) and **view-only**
  (anything arriving through a proxy or tunnel, such as a Cloudflare tunnel). The operator position is stored only in
  the server settings and is hidden from viewers unless you allow it.
- Messages are stored in one SQLite database file (`messages.db`) in the data folder, which other programs can open (the `messages` view is the readable table); all times are UTC.

## Quick start (Windows)

1. Download the latest zip from the **Releases** page and unpack it anywhere.
2. Run `navtexd.exe` (double-click it, or start it from a command prompt). It listens to the system's default audio
   input, opens its web page in your browser (turn this off with the `server.open_browser` option), and prints the
   address, normally <http://127.0.0.1:8080/>. If that port is already in use it
   takes the next free one and says so.
3. Open the page, go to the **Options** tab, and choose the audio input and your position. Everything can be changed
   there; settings are saved in the `navtex-data` folder next to the program and used again at the next start.

The program writes its settings, message log and station table to the data folder (`navtex-data` next to the program
by default), so unpack it somewhere you can write to, such as your Documents or a folder on your desktop, and not into
`C:\Program Files`. It prints the folder it uses (`data folder: ...`) when it starts; use `-data DIR` to choose another.

Windows SmartScreen or your antivirus may warn about an unsigned program the first time. Check the SHA-256 checksum
published with the release, or build the program yourself from source.

To list audio devices and start with one of them:

```
navtexd -list-devices
navtexd -device "CABLE Output" -centre 517000
```

`-centre` is the receiver dial frequency in Hz, so that the decoder knows where the carrier is in the audio.
The default expects the carrier near 1000 Hz of audio. It is stored as `input.<source>.lo_below_hz`, the distance of the LO
below the channel frequency (1000 Hz; 3000 Hz for a radio), so the LO follows when the channel frequency is changed; the
Options page shows the resulting LO next to it. (A WAV file keeps an absolute `centre_hz`, because a recording has a fixed centre.)

**One input for several channels.** If your receiver delivers a single wide I/Q stream that contains more than one NAVTEX
frequency (for example 490 and 518 kHz), set `input.shared_from` of the second channel to the number of the first (Options,
Channel 2, Input: *same input as channel 1*). The first channel opens the input; the other decodes its own carrier from the same
samples. The stream's sample rate and centre must cover both channels, otherwise the channel reports an error.

## Common options

| Option | Meaning |
|---|---|
| `-listen ADDR` | Web server address. Default `127.0.0.1:8080` (the next free port is used if it is busy); `:8080` serves the LAN; `off` disables it. An address given here is never changed. |
| `-tunnel ADDR` | Extra view-only listener, e.g. `127.0.0.1:8081` for a tunnel. |
| `-data DIR` | Data folder (settings, messages, station table). Default: `navtex-data` next to the program. |
| `-config FILE` | Use this JSON settings file instead of `settings.json` in the data folder (`-dump-config` prints the effective settings). |
| `-realtime` | Play a WAV file back at its real speed instead of as fast as possible (for trying the web interface). |
| `-in FILE` | Decode a WAV file instead of live audio (the default input is the system's default audio device). Mono is real audio; stereo is I/Q. |
| `-device NAME` | Live audio device (part of the name). `-list-devices` lists them. |
| `-radio ADDRESS` | Take I/Q from an OpenHPSDR radio (Protocol 1 or 2) at this address, or `auto` to search the local network. The radio is tuned for you (receiver LO = channel − 3 kHz unless `-centre` is given); `-rate` picks 48000, 96000, 192000 or 384000 Hz. Not every radio supports every rate or both protocols; check the radio's documentation. The address is remembered for the next start (change it on the Options page). The last four radios that worked are kept (most recent first) in `radios.json` in the data folder and offered in the Options dropdown and in the header **Input** selector, which switches between audio and radio without visiting Options. With several radios on the network, a previously used one is preferred, otherwise the only idle one; if it is ambiguous, the log lists them and you pick one. Only one program can use a radio address at a time, so close Thetis / SDRConnect first. Channels of this program that use the same address share the radio: it is asked for one receiver (down-converter) per channel, each tuned to its own channel, so 518, 490 and 424 kHz can all come from one radio and one antenna. All of them need the same sample rate and the same protocol; a Protocol 1 stream carries up to 8 receivers, and some radios offer fewer. With `input.hpsdr.protocol` = 2 the radio is spoken to in Protocol 2 (one I/Q stream per receiver). If a radio is not found by the search, give its address. UberSDR presents itself as both a Protocol 1 and a Protocol 2 radio: the Protocol 1 radio has a single receiver, so use Protocol 2 when channels that are far apart (such as 518 kHz and 4209.5 kHz) need several receivers. UberSDR's bridge serves one client at a time, so close other programs that use it. |
| `-stdin` | Read raw samples from stdin. |
| `-channel HZ` | Which NAVTEX channel, in Hz: 518000 (default), 490000, 486000, 424000 or 4209500. |
| `-rate HZ`, `-centre HZ`, `-carrier HZ` | Sample rate, receiver (dial) frequency, and a fixed carrier position (turns autotune off) for the selected input. Every kind of input (audio device, radio, raw stream, WAV file) has its own group of options (`input.device.*`, `input.hpsdr.*`, `input.stdin.*`, `input.file.*`) with its own rate, centre, autotune and carrier, shown for the selected source on the Options page (Input tab). |
| `-start "yyyy-mm-dd hh:mm:ss"` | UTC start time for file or stdin input. |
| `-set path=value` | Override any option, e.g. `-set decoder.unreadable=star`. |
| `-options`, `-dump-config` | List all options / print the current configuration. |
| `-list`, `-show ID` | Print the stored messages / one message and exit. |
| `-v` | Verbose output. |

Run `navtexd -h` for the complete list.

### Fewer junk fragments in the Log
Text received outside any ZCZC...NNNN message is kept as a "fragment". Much of it is noise. On the Options page (the Channel tab of each channel,
Message segmentation; every channel has its own settings) two settings thin it out: `min_fragment_chars` (fewer visible characters than this: dropped) and the word
test, `min_fragment_words` words of at least `min_fragment_word_letters` letters (0 = no word test, the default). With
`fragment_words_after_autocorrect` on, words repaired from the vocabulary count too. `fragment_words_vocabulary` decides what counts as a word: `on` = only words found in the
vocabulary (it holds words of 5 letters or more), `off` = any run of letters, `auto` (default) = `on` at 518 kHz, `off` on every other channel. Dropped fragments are not stored; the System
Log notes each one ("fragment not stored (N words ...)") so that you can tune the numbers. Messages are never affected.

### Soft and hard framing (per channel)
`decoder.framing` (Options, Decoder tab of each channel; shown in sudo mode) chooses how the decoder finds the character alignment. `soft` (the default since v0.9) scores all alignments from the 35-bit repetition of every character and locks on the accumulated evidence, so it works in more noise, follows a
one-bit slip or a change of station, and tries both polarities by itself; `hard` needs ten valid 4-of-7 words in a row. With `soft`, characters it cannot trust are printed as `~` (or `!` where the two copies each look valid but
differ). The soft lock needs a few seconds of evidence before it locks (the text from before the lock is recovered), reads the bit order as LSB first, and does not use
`unshift_on_space`, `lock_words`, `unlock_bad_words`, the parity and re-lock options. Changing the option restarts the channel. To compare the two on the same signal, give two channels the same input (`shared_from`) and set one to `hard` and the other to `soft`.
Settings saved by an earlier version are moved to `soft` once, at the first start of v0.9 (the console and the system log say so; the old file is kept as `settings.pre-soft.json`); set `hard` again on a channel where you want it, and it stays.
The soft lock is a port of the one in [navtex-rs](https://github.com/bgm60/navtex-rs); see `docs/soft-lock-design.md`.

### Comparing two channels automatically
To see where two channels differ (two framing methods, two settings, two receivers on the same signal) without watching, switch on `compare.enabled` (Options, Clips and comparison) and choose
`compare.channel_a` and `compare.channel_b`. Each finished message is paired with the other channel's copy by its frequency and ZCZC group (for example `EA78`) and a start time within
`pair_s`, so small timing differences do not matter. The texts are lined up character by character (white space and case are ignored; `~` and `*` count as the same unreadable mark). When they
differ by at least `min_differences` characters, or one channel has no copy of a message after `wait_s`, the System Log gets a `COMPARE` line and an audio clip is saved with the clip function
(`clips`; the clip keeps `before_s` seconds before the moment of detection, so make it longer than your longest message plus `wait_s`). The clip's .json file carries `note` (what differed) and
The Compare clip holds the audio of both channels (one file if they share an input). With `clips.all_channels` on, every manual and automatic clip holds the audio of every active input, one WAV per input (`..._ch1.wav`, `..._ch2.wav`, same `group` in the .json), which helps when channels listen to different signals. Whatever the option, each .json lists the settings of all active channels under `all_channels`.
`detail` (each difference with its position and surrounding text). Replay the clip with different settings to find out which channel was right.

### Audio clips and memory
The clip function keeps the last `clips.before_s` seconds of each input in memory (plus `after_s` seconds after the button press). The buffers of all channels together may use at most
`clips.max_memory_mb` (Options, Clips and comparison; default 500 MB; 70 s of 192 kHz I/Q is about 108 MB, 70 s of 48 kHz audio about 13 MB). A buffer that does not fit is shortened, and
when nothing is left the clip function is off for that input; the System Log says so. On a small computer the buffer is also limited to a quarter of the memory that is free when the channel starts,
because saving a clip needs a second copy of it for a moment. The limit is read when a channel starts: change it, then restart the channel.

### Bandwidth over the internet
The page files and the JSON answers of the API are compressed (gzip), and page files carry an ETag so that a reload costs a few bytes. View-only clients (anything arriving through a proxy or
tunnel) get a compact live feed: the spectrum of every channel as 8-bit values in 1 dB steps, sent as the change from the previous frame (deflated, with a full frame every 10 s), at most
2 frames a second per channel and without the unfiltered trace, and the meters 4 times a second. One channel costs about 1.3 kB/s instead of about 40 kB/s. Administrators on the local network
keep the full-resolution feed. Browsers without `DecompressionStream` (before 2022) get the full feed.

### Running two copies

Each copy needs its own data folder, and a copy refuses to start on a folder that another copy is using. The simplest
way is to unpack the zip into a second folder (for example `C:\navtexd2`) and start it from there. It keeps its settings
and messages next to its own program, and takes the next free web port (8081, ...). Set a different audio input and
frequency in each copy, for example 518 kHz in one and 490 kHz in the other.

### More channels

One copy can also decode up to four channels at once, each from its own input (sound cards or virtual cables, radios, a
file for testing; a sound card that other programs can share, such as a virtual cable, may feed several channels), with its own frequency, filter, blanker, timing and decoder settings. Switch it on with `enabled`
on the Options page (Channels tab), or with the "+ Add channel" chip under the header, then give it an input and frequency. `channel.name` and `channel.comment` (and
`extra.0.channel.name` / `.comment`, and so on) label a channel; the comment is stored with each record received on it, and records carry
the channel that received them. While it is on, system-log lines are tagged with the channel's name. One line per channel under the header (click its name)
selects the channel the page shows: the header controls, spectrum, meters, in-progress text, Save clip and the Signal tab
follow it, and the Log tab gets a Channel filter and a channel badge on each record. The header has one small spectrum per channel (click one to select that channel and open the Spectrum tab; LOG/LIN is set there, per channel), and the Auto (carrier auto-tune) checkbox and LOCK light are on the channel's line (LOCK is greyed out while Auto is off). To enter a carrier by hand, switch Auto off and drag the dashed line, or use Options. The Options page has a tab per channel (Channel 1 to
Channel 4) with that channel's settings. Settings from an older version's `second` group are carried over automatically.

## Updating

Once a day navtexd asks GitHub whether a newer version has been released (`update.check`, on the Options page under
Network; nothing about your installation is sent). When there is one, administrators see a green "v… available" badge
at the bottom right of the page. Click it to see what is new and **Install**: navtexd downloads the package for your
system, checks it (below), saves the settings and the message log in `navtex-data/backups`, puts the new program in
place of the old one, keeps the old one beside it as `navtexd.exe.old` (`navtexd.old` on Linux), and restarts. Open pages
reload by themselves. Install needs the program's folder to be writable by the user navtexd runs as.

To go back, use **Go back to v…** in the same box (also reached by clicking the version number at the bottom right).
It puts the old program back with the settings saved when it was upgraded (setting changes made since then are lost;
the message log stays as it is). If the new version does not start at all, stop it and run `navtexd -rollback` (with
`-data DIR` if you use another data folder), or rename the files yourself.

Every release has a `SHA256SUMS-v….txt` file and its signature, `SHA256SUMS-v….txt.sig`, made with the project's
release key. navtexd installs a package only if the signature matches the key built into it and the package matches
its checksum, so a changed or damaged download is refused. Updating by hand (unpacking the new zip over the old
program) works as before.

## Security notes

- By default the web server listens on the loopback address only. Use `-listen :8080` only on a network you trust.
- Browsers on the local machine or a private network have full (administrator) access and never need a password.
  Requests from elsewhere, or that come through a proxy or tunnel (Cloudflare and similar), are view-only, and write
  requests must carry the `X-Navtex` header.
- To administer navtexd from outside the local network, turn on `server.remote_admin` and set an access token
  (`server.token`, at least 16 characters; the Generate button makes one). A browser that logs in with it gets full
  access, so keep the token secret, use it only over HTTPS (for example through a tunnel), and change it if it leaks.
  Wrong tokens are rate-limited.
- Looking up the location of connecting browsers (`server.geo_lookup`) is off by default, because it sends client
  addresses to an external service.
- The update check sends nothing but an ordinary request for the latest release to GitHub; it can be turned off with
  `update.check`.

## Building from source

Requires Go 1.24 or newer.

```
go build ./cmd/navtexd
go test ./...
```

For Windows from another system: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/navtexd`.

More detail is in `docs/` (`SERVER_DESIGN.md` for the server and client, `DESIGN.md` for the decoder).

## License

Copyright (C) 2026 Dan Clementi

This program is free software: you can redistribute it and/or modify it under the terms of the GNU General Public
License, version 3, as published by the Free Software Foundation. It is distributed WITHOUT ANY WARRANTY. See
[LICENSE](LICENSE).

The station list and word list shipped with the program are compiled from public sources for convenience. If you
believe any of it should not be included, please open an issue.

NAVTEX is a service of the IMO/IHO; this project is not affiliated with or endorsed by either, nor by the authors of YaND.

Third-party material (icons, the soft lock): see `THIRD_PARTY_NOTICES.md`.
