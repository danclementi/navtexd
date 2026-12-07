# Evaluation harness

`navtexeval` decodes every saved clip and compares the result with a stored baseline. Run it before and after a change
to the signal chain: a change that helps one clip and hurts another shows up at once.

    navtexeval.exe                          compare with eval\baseline.json; exit code 1 if any clip got worse
    navtexeval.exe -update                  accept the present results as the new baseline
    navtexeval.exe -set receiver.blanker_threshold=0
                                            the same clips with one option changed (ablation); never use with -update
    navtexeval.exe -only 518 -v             only cases with "518" in the name; show where the text first differs
    navtexeval.exe -list                    the cases
    navtexeval.exe -text out\               also write every decoded text to a folder (to diff with any tool)

Run it from the repository root (`go run ./cmd/navtexeval` works too). It reads `navtex-data\clips` (`-clips` changes
that) and keeps its files in `eval\` (`-dir`). About a minute for the present 20 cases (`-j` sets how many run at once).

## What it reports

Per case: seconds, decoded characters (white space not counted), unreadable characters (`~`), complete messages
(ZCZC..NNNN), time of the first framing lock, number of unlocks, and a verdict against the baseline:

* `same` - the decoded text is identical.
* `changed` - the text differs but no figure moved beyond the tolerance.
* `better` / `worse` / `mixed` - figures moved beyond the tolerance: unreadable characters (+-2), messages (any),
  first lock (+-1 s), unlocks (+-1), lock lost altogether. Change the tolerances with `-tol-unreadable`, `-tol-lock`,
  `-tol-unlocks`.
* `new` - no baseline for the case yet.

A case tagged `noise` is a recording without a signal: any text, message or lock there counts as worse.
`worse` and `mixed` show where the text first differs. The exit code is 1 for them (and with `-strict` for `changed`),
so the harness can gate a commit.

## Cases

Every WAV in the clips folder is a case, named like the file. `eval\manifest.json` adds to that:

* tuning: the channel and centre frequency come from the clip's `.json` file (the one the Clip button writes), else the
  channel is 424 kHz when the centre frequency in the file name is near it and 518 kHz otherwise. Put
  `channel_khz` / `centre_hz` in the manifest for anything else (490 kHz, a clip without a sidecar, real audio);
* more cases from one clip: another `name`, `clip`, and `sets` (`option=value`, as for `navtex -set`), for example
  the strong clean clip with a 10 / 20 / 40 Hz notch on its carrier centre;
* `tags`: `noise`, plus any label you like (`interferer`, `notch`, `fade`, `weak`);
* `skip`: clips to leave out.

Every case runs with the program's default options (not the options the clip was recorded with), so the baseline does
not depend on any one person's settings.

## Clips that are not on this machine

A case whose clip is not in the clips folder is not run; the report lists it ("baseline cases not run") and it does not
count as a failure. `-update` keeps the baseline entries of cases it did not run; `-update -prune` on a full run drops
them. So a machine with only some of the clips can still run the harness, and an update there cannot lose the entries
of clips it does not have.

## Adding clips

Keep the marginal ones: fades, weak signals, interference, other stations. A clip that decodes badly is worth more
than ten that decode well. After adding a clip run `navtexeval.exe -only <name>`, look at the text, and
`navtexeval.exe -only <name> -update` to store it (an update leaves the other cases alone). Commit `eval\baseline.json` and `eval\baseline\*.txt` with the change that moved them.

## Mining recordings

The record button (see the overview) saves hours of the post-down-converter signal. To find clips worth keeping, run
each recording through the decoder (`navtex -in rec_....wav -channel 518 -centre 518000`, or the same with `-channel 490
-centre 490000`) and look at where it unlocked, lost the carrier, found a carrier with no text, or printed many unreadable
characters. Cut a minute or two around each such place as a clip (same format, with its .json) and add it as described
above. The rate in the recording's .json is used for the replay, so a recording replays at its exact rate.

A recording's .json also holds the receiver and decoder settings the live decoder used (the search range of that
channel, for one). `navtex -in rec_....wav -saved ...` and `navtexeval -saved` apply them, so a replay behaves as the
live channel did; without `-saved` the defaults are used, which is what the baseline is made with (`-update` refuses
`-saved`). Replay whole hours that way, not just clips: some false carriers appear only after a long history.

## Caveats

* The baseline was made on one machine. If a first run on another computer reports `changed` everywhere, the
  floating-point results differ in the last bits; look at one case with `-v` before trusting anything else.
* Unreadable characters and messages are measures of the text, not of the signal: a clip with no messages can still
  show a large gain in readable text. Always look at the text of anything that moved.
* The corpus is small. A change that is neutral here can still hurt a signal that is not in it.
* It runs the decoder as the console program does (`internal/pipeline`): the messages are counted by its simple
  ZCZC..NNNN parser (`internal/navtex`), not by the segmenter that the server uses (`internal/segment`, which also
  recognises a damaged ZCZC and makes fragments of text outside a message). The decoded text is the same in both; what
  the server does with it (identification, autocorrection, the Chinese reader, the record queue) is not measured here.
