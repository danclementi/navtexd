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

## Adding clips

Keep the marginal ones: fades, weak signals, interference, other stations. A clip that decodes badly is worth more
than ten that decode well. After adding a clip run `navtexeval.exe -only <name>`, look at the text, and
`navtexeval.exe -only <name> -update` to store it (a partial update leaves the other cases alone; a full `-update`
rebuilds the baseline). Commit `eval\baseline.json` and `eval\baseline\*.txt` with the change that moved them.

## Caveats

* The baseline was made on one machine. If a first run on another computer reports `changed` everywhere, the
  floating-point results differ in the last bits; look at one case with `-v` before trusting anything else.
* Unreadable characters and messages are measures of the text, not of the signal: a clip with no messages can still
  show a large gain in readable text. Always look at the text of anything that moved.
* The corpus is small. A change that is neutral here can still hurt a signal that is not in it.
