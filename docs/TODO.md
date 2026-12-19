# To do

A running list. Move finished items to the bottom or delete them.

## Next
- **Tests that run everywhere:** the decoder regression tests (block invariance, end to end, receiver, decoder; 17 tests)
  skip when `testdata/` recordings are absent, which is the case in a fresh clone. Write a small Go test helper that
  synthesises SITOR-B / FSK audio (known text, adjustable SNR, carrier offset, drift, impulse noise) so they always run.
- **Coverage** (December 2026): `source` 22 %, `app` about 50 %, `catalog` 65 %, `server` 72 %, `capture` none (it needs a
  sound card); the rest is above 75 %. `app` tests can now replace the input with `openSource` (see `lifecycle_test.go`).
- **Retest** the packet-loss burst reporting on the other radios.
- **Inverted polarity in the log:** when a message (or part of one) was decoded with the tones the other way round (the
  decoder locked at polarity -1, as with a receiver in LSB or a mirrored I/Q input), say so in its record: e.g. a mark in
  the Log row and the Review fields, and a line in the record's details (which polarity, for which lines if it changed
  within the message). The decoder knows the polarity of each lock; it has to be carried with the lines into the record.
  Also usable in a filter and by the assistants (log_get).
- **Review tab and pane: less crowded.** Too many controls and fields at once; regroup them, keep the fields that are
  used most in view and move the rest out of the way (nothing may move or change size when an operation is done).
- **Review: right-click menu** with every operation that can be done there (station, B1/NAVAREA, comment, reverse,
  accept reversals, undo, delete, copy, report, previous/next...), as the Log tab already has (SERVER_DESIGN section 47).
- **Review: the message's look.** Some users object to the teletype appearance (bright text on black). Offer a quieter
  theme (e.g. dark text on the page's own background, or follow light/dark mode), carefully: the text pane also shows
  keyword highlights, autocorrected words, reversal candidates and accepted reversals, and each must stay distinct
  and readable in every theme (check contrast in light and dark mode).

## Next (after the v0.12 code review, SERVER_DESIGN section 59)
- **An end-to-end check through the Runner:** the record queue was checked by decoding the corpus clips through a Runner
  and comparing the stored records before and after (all identical). That check is not in the repo; a `navtexeval` mode
  that runs the clips through `app.Runner` (segmenter, identification, autocorrection, store) would measure what the server
  stores, which the harness does not (see eval/README.md, Caveats).
- **Left as they are on purpose:** the identification strictness is a process-wide atomic setting (one Runner per process);
  the `control` handler's switch (173 lines) and `log.js` (1700 lines) are long but not fragile; split them when they next grow.

## Next (channels)
Four channels exist (`extra.*`, SERVER_DESIGN section 33); still to do:
- **UI left:** channel badge and filter in Report, Database and Statistics (the Log tab and Status recent records have them);
  Statistics follows channel 0 only (Report and Database are meant to stay channel-agnostic).
- **Spectrum tab:** show several channels at once (2x2 grid); the header shows the last two channels selected.
- **Quality history** per channel (Statistics shows channel 0 only), per-channel log file option.
- **Same frequency on both channels:** records show up twice in the shared tabs until a combiner exists (see the combining
  experiment: only separate receivers or antennas have independent errors worth combining).

## Next (figures marks, SERVER_DESIGN section 56)
The letters D, F, G, H and J keep a mark (`$ ! & # ;`) in the figures shift on every channel (`internal/textmark`), so that the reverse box restores them; a mark counts as unreadable wherever `~` does.
- **Later, if wanted:** a mark is a known letter, not an error: the autocorrection could use the letter (reverse the word) instead of a wildcard, and the unreadable counts could report marks apart.
- **486:** the long body line that stays in the figures shift (cause of record 0x3189; the return to letters at the second figure mark, section 64, should now end such a line: the 486 clips gained there, check on a live record); a preview of the decoded Chinese in the reverse box; a real 486 clip with a long figures stretch for the corpus.
- **424 kHz:** nothing to do for the marks (no shifts); the squares after Accept on Japanese text are not explained yet.

## Next (Timeline tab, SERVER_DESIGN section 58)
Done: rows of 10 minutes over twelve hours each way, the Pri column, channel and frequency filters, slot letters, frequency colours, path marks from darkness (section 60). Next to think about: how much time the window shows and where (zoom, collapsing the hours when the receiver is in daylight); maybe the NOAA planetary K index for storms on high-latitude paths. Also possible: local time next to UTC, a click on a row to open its messages in the Log, the priority list per channel.

## UI ideas (not started; build only when asked)



## Next (radio input)

- **HPSDR / Metis input:** works over the air on the QMtech and Red Pitaya (Pavel Demin's images), on a Hermes (firmware 15) and on
  an UberSDR (reports itself as a Hermes Lite, firmware 62). All four needed I and Q exchanged, so the program now always exchanges
  them and `input.hpsdr.mirror_iq` (default off) undoes it for a radio that still comes out mirrored; the old `swap_iq` setting is
  ignored. None of Thetis, SparkSDR or PowerSDR has such an option, which means they use the radios' order as it is and our
  convention was the reverse. The Hermes needs the duplex bit set, or it tunes receiver 1 to the transmit frequency, and answers a
  discovery request only when it is broadcast (a typed address now also broadcasts it). Watch packet loss on the LAN.
  Automatic I/Q detection was postponed: with 490 and 518 kHz decoded together the two carriers may lie on opposite sides of the centre.
- **Hermes controls:** attenuator, preamp, dither, random; ADC-overload indicator in the header; read the Hermes gateware
  (see `docs/HPSDR_DESIGN.md`, section 5, open questions).
- **Try the shared radio on real hardware** (several channels on one PDSDR or Red Pitaya address; the UberSDR is a different case). The
  number of receivers a given image offers is not read from the radio; if it offers fewer than 8, the extra channel gets no data.

## Later
- One-line Linux installer script (download the right release binary for the machine, check its SHA-256, create a systemd
  unit; no Docker): needs Linux arm64 / armv7 release builds first. Raspberry Pi 3 / 4 section in the README; try
  `parec` against a virtual sink, and fall back to `arecord` if `parec` fails.
- Packaging: Windows service, systemd unit, installer; code signing against SmartScreen warnings. (The update notice
  and the signed one-click upgrade are done, SERVER_DESIGN §61; a systemd unit needs nothing special for it.)
- Counting installations: set aside (no simple mechanism without collecting data).
- Linux build and test.
- Decoder quality: indicator for how well the DX and RX copies of each character agree.
- Reading YaND's DX-ATLAS `.csv` export (not a log; the YaND database and report import is done, SERVER_DESIGN §45).

## Decided against
- A vocabulary editor (the current word lists stay).
- Per-record edit before the report (Edit report works on the whole text).
