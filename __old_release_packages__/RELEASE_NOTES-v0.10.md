## navtexd v0.10

### Changed
- **The station table is now `navtexd_stations.txt`** in the data folder (it was `YAND_STATIONS.txt`). At the first start your existing `YAND_STATIONS.txt` is copied to the new name and renamed `YAND_STATIONS.old`; nothing in it changes. The table that comes with the program now includes the 424, 486 and 4209.5 kHz stations. A table you already have is not changed: import `navtexd_station_addendum.txt` from the release with **Merge** (Stations tab, Import table) to add them. Merging keeps your own stations and keywords, and the table is saved to the backups folder first. Use Identify again to apply the new stations to messages already logged.
- **Soft framing is now the default** (`decoder.framing`). Settings saved by an earlier version are moved to soft once, at the first start (the console and the system log say so; the old file is kept as `settings.pre-soft.json`). If you want hard framing on a channel, set it back in Options; it stays that way.
- Stations are now identified in records by their own key, not by their row in `YAND_STATIONS.txt`. You can reorder, insert, add and delete rows of the file (for example in Excel) without records pointing to the wrong station. The log database is upgraded at the first start (a backup is made first).

### New
- **4209.5 kHz**: the station file accepts decimal frequencies and fewer than six time slots; the Schedule and Stations tabs offer 4209.5.
- **Merging a station file** (Stations tab, Import table): besides replacing the table, a file can be merged into it. Stations you lack are added, and the keywords of the file are added to your stations' lists without removing yours (or, if you choose, the file's rows replace yours). The table is saved to the backups folder first. This is the way to receive improved keywords for a few stations: import a file that holds just those lines.
- **Identify again** (Log tab, Database): gives a station to unidentified messages using the current keywords, with a count first and one Undo.
- **Prune** (Log tab, Database): delete by date, distance, both, or UNID, as one undoable step after a backup.
- **Message pane** under the Log list shows the selected record's text. Drag the splitter between them to change its height (Up/Down keys also work; double-click hides or shows it). The height is remembered in the browser.
- **OpenHPSDR Protocol 2** (Options, Input: `input.hpsdr.protocol` = 2) for radios that offer several receivers only through it, for example the HPSDR bridge of UberSDR (its Protocol 1 side serves one receiver). Give the radio's address; all channels of one radio need the same protocol and sample rate. Receive only; tested against the HPSDR bridge built into UberSDR.
- **Chinese NAVTEX (486 kHz)**: the Chinese text of the national service is decoded and shown in the Log and the message pane ("show autocorrections"; untick it for the received letters). Unreadable characters show as □. The station is named by its ID letter from the 486 kHz rows of the station table (the six Chinese stations are in the table that comes with the program and in `navtexd_station_addendum.txt`).
- **Other-letter candidates**: when B1 may have been misread, stations of other ID letters that are due to transmit at that time and whose keywords are in the text are listed among the candidates of an unidentified message (never named by themselves). Why? says so.
- **Why? panel** in the message pop-up: every scored station in a grid (total, UID, GID, slot, distance, history), with a Use button. Unidentified messages open it by default.
- **Override** in the message pop-up: choose any station of the frequency, **Identify again** (score this message from scratch), or **UNID (keep unidentified)**, which stays until you change it.
- **Shift reverser**: stretches decoded in the wrong shift are found and shown reversed, click to accept. Select any message text and its reversal appears in the box; Accept puts it into the message, Clear unselects. Checkboxes: show autocorrections, show reversal candidates, reverse all text (Delete is disabled while it is on).
- The Log filter selects **several frequencies, channels and kinds** at once (check boxes with ALL and CLEAR, like NAVAREA and ID letter).
- The shift reverser also finds `ZCZC` and `NNNN` decoded in the wrong shift, with the identification group after `ZCZC`.
- The message start shows its time slot in brackets, for example `[K]`.
- Keywords of several words are highlighted in the message text.
- `server.tab_title`: text on the browser tab, to tell several instances apart.

### Fixed
- **Better identification of messages without a station name** (for example Norwegian and Swedish stations on 518 kHz). A general keyword is now shared only with the stations that could have sent the message (same ID letter, and in or just after their time slot), not with every station of the frequency. Use Identify again (Log tab, Database) to apply it to messages already logged.
- A false "port in use" warning for an ordinary all-interfaces listener (`:8080`).
- The Log tab opens at the newest record the first time.
