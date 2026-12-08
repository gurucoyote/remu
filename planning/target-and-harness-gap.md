# Zielbild und Messlücke

Datum: 2026-12-05
Projekt: remu
Quelle des Zielbilds: Martin, 05.12.2026, nach dem suntoad-Strang vom 04.12.

## Ziel in einem Satz

Ein tmux-artiges Teilen von Terminalsitzungen, das ein Mensch mit echtem
Terminal und ein Agent gleichzeitig benutzen, und mit dem der Agent Ein- und
Ausgaben von CLI- und TUI-Programmen messen und deren Entwicklung begleiten
kann.

Drei Aufgaben, in dieser Reihenfolge:

1. Sitzung teilen: eine echte PTY, mehrere Betrachter, eine Eingabehoheit,
   detach und reattach, Aufzeichnung.
2. Messen: rohe Ein- und Ausgabe mit Zeit, Größe, Rückgabewert; Schirm als
   lesbarer Zustand daneben.
3. Begleiten: Tasten schicken, auf ein Muster warten, Schirm abgleichen, aus
   einem Skript heraus, während ein Mensch daneben im selben Terminal sitzt.

## Was suntoad am 04.12. gezeigt hat

Der Shell-Puffer in `st` wurde mit tmux gefahren und gemessen:

- `tmux new-session` mit fester Größe, dann `tmux send-keys` für Tasten.
- `tmux capture-pane` für das sichtbare Bild.
- `tmux pipe-pane` in eine Datei, danach `xxd`, für die Rohbytes.
- Zeichenweise `send-keys` mit Pausen, um zu sehen, wann welcher Text
  erscheint.

Dabei entstanden: echtes PTY im Shell-Puffer, eigener Schirmspeicher,
Rohzeichen für Pfeile, Esc und Strg, Live-Abfrage alle 200 ms.

`scripts/st-session.sh` fährt `st` in einer tmux-Sitzung mit Shell dahinter,
weil die Sitzung sonst mit dem Programm endet und der Mensch mit "exited"
herausfliegt.

## Wo tmux für diesen Zweck nicht trägt

Belegt in den suntoad-Läufen, nicht allgemein behauptet:

- tmux besitzt den Schirm und zeichnet neu. `capture-pane` liefert Text, keine
  Attribute, keinen Cursor, keinen Alternativschirm-Zustand.
- `send-keys` kann nicht jede Folge ausdrücken; Shift-Enter ging im tmux nur
  mit Kitty-Protokoll, das dort fehlt.
- Die Sitzung hängt am laufenden Befehl; mit dem Programm endet sie.
- Fenster, Panes, Prefix-Taste und Konfiguration werden nicht gebraucht.
- Rohstrom und gerenderter Schirm sind nicht getrennt: man bekommt entweder
  Bytes (`pipe-pane`) oder tmux' Auslegung (`capture-pane`).

## Anforderungen an remu, abgeleitet daraus

Sitzungskern (vorhanden):

- eine echte PTY, mehrere Betrachter, ein Controller
- acquire/release mit Rückgabe an den vorherigen Controller
- Aufzeichnung, Replay, attach auf gestoppte Sitzung
- Schirm-Snapshot mit Text, Cursor, Alternativschirm, Größe

Messbetrieb (fehlt):

1. Nicht-interaktiv Eingabe schicken: `send`, auch einzelne Bytes, Steuerzeichen
   und Tastenfolgen.
2. Auf Bedingung warten: Muster im Schirm oder Prozessende, mit Zeitgrenze.
3. Schirm mit Attributen abziehen: Farbe, fett, Cursor, Modus; nicht nur Text.
4. Aufzeichnung mit Zeitstempeln, Resize-Ereignissen und Rückgabewert.
5. Sitzung, die das Programm überlebt, mit letztem Schirm und Rückgabewert.
6. Skriptmodus: senden, warten, abgleichen, Ergebnis als Exit-Code.
7. Maschinenlesbare Ausgabe für alles, was ein Agent abfragt.

## Abgrenzung

- tmux, Zellij: Bedienung für Menschen, Panes und Layout; Schirm gehört dem
  Multiplexer, Rohstrom geht verloren.
- dtach, abduco, atch: nur Sitzung, kein Schirm, keine Messung.
- expect, pexpect: Rohstrom-Muster, kein Schirmmodell; kein Teilen mit einem
  Menschen.
- asciinema, script, ttyrec: Aufzeichnung ohne Steuerung und ohne Schirm.
- Neue Agenten-Multiplexer 2026 (Herdr, Quil, TuiOS, tty7, wmux): Sitzungen
  für Agentenflotten, teils eigener Schirm und Socket-API, aber auf Bedienung
  und Status ausgerichtet, nicht auf Messen und nicht auf einen blinden
  Menschen mit Screenreader.
- Testwerkzeuge (Microsoft tui-test, Termless, smartcli-toolkit, terminal-mcp):
  nah dran am Messen, aber als Bibliothek oder MCP-Server, nicht als geteilte
  Sitzung mit Rohstrom-Wahrheit.

Die Nische von remu ist die Kombination: geteilte Sitzung plus roher Strom
als Wahrheit plus Schirm als Nebenkanal plus Messbefehle für den Agenten.

## Entscheidungen (06.12.2026)

- **Name: remu bleibt.** Kein Wechsel auf einen Kandidaten aus dem
  Bazaarat-Deck; das kostet Repo, Binary und Doku und bringt keinen Nutzen.
- **Der Agent spricht über die CLI, nicht über MCP.** Grund: die CLI liefert
  alles, was ein Agent braucht (JSON, Exitcodes, `expect` in einem Aufruf), und
  tmux löst dasselbe Problem genauso. Ein MCP-Server würde einen zweiten
  langlebigen Prozess und eine Abhängigkeit einführen; falls später gebraucht,
  kann er die CLI aufrufen, ohne den Kern zu ändern.
- **Agenten-Eingaben werden markiert, aber nicht im Terminal.** Jedes Byte im
  Terminal ist Eingabe an das laufende Programm; ein sichtbarer Marker dort
  würde vim, less oder eine Shell treffen. Darum trägt jede Eingabe über
  `send`, `expect` und `tmux send-keys` ein `--as NAME`, und der Daemon
  protokolliert Herkunft und Bytezahl als `input`-Ereignis ohne die Bytes
  (Passwörter), plus `last_input_from`/`last_input_at` in Metadaten und status.
  Wer direkt am angeschlossenen Terminal tippt, ist per Definition der Mensch.
- **Drahtformat bleibt JSON-Zeilen** über den Unix-Socket. tmux' Control Mode
  zeigt, dass ein knapper Textrahmen funktioniert, aber JSON ist für Agenten
  direkt auswertbar und hat sich hier bewährt.
- **Messen liegt im selben Binary** als Unterkommandos mit eigener Hilfe
  (`status --json`, `screen --json`, `diff`, `wait`, `expect`), kein zweites
  Werkzeug.
- **Text plus Cursor ist die Vorgabe, Attribute sind optional**
  (`screen --attrs`), weil ein Screenreader- oder Textabgleich ohne Farben
  auskommt und Farben nur bei Bedarf gebraucht werden.
- **Terminalabfragen beantwortet remu, nicht das angeschlossene Terminal.**
  DA2, OSC 10/11 und die Cursorposition (CSI 6n) kommen zentral aus dem
  Schirmmodell, die Abfrage selbst erreicht keinen Client. Grund: sonst hängt
  die Antwort davon ab, ob und wer angeschlossen ist, mehrere Clients
  antworten mehrfach, und ein Terminal, das nicht antwortet, lässt das Kind
  warten. Preis, offen benannt: das echte Terminal des Menschen wird nicht
  gefragt; weichen Modell und Wirklichkeit ab, gilt das Modell.
- **Kein TCP-Listener, kein TLS, keine eigene Anmeldung.** Der Fernweg ist ssh
  mit StreamLocal-Weiterleitung; die Sicherheit bleibt der Unix-Socket mit
  Dateirechten.

## Offene Fragen

- Bleibt es bei einem Schritt pro `expect`-Aufruf, oder kommen mehrere Schritte
  mit Abbruchmustern in einem Aufruf?
- Braucht der Skriptmodus Regex, oder reicht Textvergleich?
- Soll `list` und `rm` über einen weitergeleiteten Socket mehr können als heute
  (kill und rm sind wirtsgebunden)?

## Verwandte Werkzeuge (Recherche 05.12.2026, nicht selbst installiert)

Klassisch:

- tmux, GNU screen, Zellij: Bedienung für Menschen, Panes, Layout.
- dtach, abduco, atch: Sitzung ohne Schirm.
- expect, pexpect mit pyte: Rohstrom-Muster, Schirm nur über Zusatz.
- script, ttyrec, asciinema: Aufzeichnung ohne Steuerung.
- ttyd: Terminal im Browser.

Agenten-Multiplexer 2026 (Namen aus Suchtreffern, Reife nicht geprüft):

- Herdr: Rust, Status je Agent, Socket-API, rund 44.000 Sterne laut Vergleich.
- Quil: neustartfeste Sitzungen, MCP-Server, ConPTY.
- TuiOS, tty7, wmux, Pane/RunPane, Rex, Tern, cmux, agent-manager.

Test- und Steuerwerkzeuge:

- Microsoft tui-test: Schirmtext und Stile im Test.
- Termless: TypeScript, Zellmodell, Stil-Assertions, Screenshots.
- smartcli-toolkit: pyte-Schirm, CLI und MCP, wait-regex.
- terminal-mcp: MCP-Server, session_send/session_read, snapshot und diff.
- termitty: Selenium-artige API, Aufzeichnung.

Was Agenten von sich aus kennen: tmux mit Abstand am besten (Terminal-Bench
fährt Agenten in tmux), expect und pexpect gelegentlich, script und asciinema
selten. Die Werkzeuge von 2026 liegen nach dem Trainingsschnitt und sind
unbekannt.

Nische von remu bleibt die Kombination, nicht die Gattung: eine Sitzung,
Rohstrom als Wahrheit, Schirm als Nebenkanal, Mensch und Agent gleichzeitig,
Review für einen blinden Nutzer, keine Panes.

## Verständlichkeitstest mit einem nackten Agenten (05.12.2026)

Aufbau: ein Subagent, nur Shell, nur ein gekürztes README, kein Quelltext,
keine Skills. Aufgabe: in einer Sitzung "echo hallo" ausführen und den Schirm
zeigen, danach aufräumen. Dauer 22 Sekunden, gelöst.

Gelungen: `start`, `status`, `screen`, `replay`, `kill`, `rm`.

Gestolpert:

- `start probe-agent bash -lc 'echo hallo'` scheiterte mit "unknown shorthand
  flag: 'l' in -lc". Ohne `--` frisst Cobra die Schalter des Kindbefehls.
- `new probe-agent2 echo hi` lief in "timed out waiting for control socket",
  weil das Kind sofort endete und `new` dann auf einen Socket wartet, den es
  nicht mehr gibt. Meldung nennt die Ursache nicht.
- `screen` gibt den Text ohne abschließenden Zeilenumbruch aus.
- `status` vor dem Start meldet "dial unix .../control.sock: no such file or directory" statt "Sitzung existiert nicht".
- Auch ein angehängtes `attach` mit gepipetem Input (`printf 'echo hallo\nexit\n' |`) läuft in denselben Timeout. Ohne TTY ist der angehängte Weg nicht benutzbar.
- Das README nennt `new` und `attach` als einzigen Einstieg, also genau die Wege mit TTY, und erwähnt `start` und `kill` gar nicht. Der einzige Weg, der ohne Menschen funktioniert, ist damit undokumentiert.
- Die Syntax `start <session> [cmd...]` ist nicht erklärt: Programm mit Argumenten oder Shell-Zeile, und dass Schalter des Kindes hinter `--` gehören.

Folgerungen:

- Jedes Beispiel im README braucht `--` vor dem Kindbefehl.
- `new` darf bei einem schnell endenden Befehl nicht in einen Timeout laufen.
- Es fehlt ein nicht-interaktiver Weg: senden, warten, lesen, Rückgabewert.
- Exit-Codes sind nicht unterscheidbar, alles endet mit 1.

## Behoben am 05.12.2026 (abends)

- `send` mit `--text`, `--raw`, `--key`, ohne TTY, ohne Hoheit; Exit 2/3/5
  (remu-sei, 69a377f).
- Exit-Codes im ganzen Binary unterscheidbar, Aufruffehler 2 (ebd.).
- `--` vor dem Kindbefehl ist optional; `start`/`new` reichen Schalter durch,
  ein sofort endendes Kind bricht mit klarer Meldung ab (remu-uif, 64259d6).
- `status` auf unbekannte Sitzung meldet die Sache, Exit 3 (ebd.).
- Metadaten werden atomar geschrieben (remu-835, 69a377f).
- Daemon beendet sich, wenn das Kind im Startfenster endet, statt einen
  Socket zu halten (remu-5c7, 64259d6).
- README auf `bin/remu`, `start`, `send`, Exit-Codes (remu-91q, 97a08b6).

Alle drei Punkte sind umgesetzt: Warten (remu-s1o, 7d2392a), Aufzeichnung mit
Zeitstempeln, Resize und Exit-Code (remu-a6e, 0a17906) und der Screen mit
Attributen und JSON-Schema (remu-anv, Schema in `planning/screen-json-v1.md`).

Aus der Liste vom 05.12.2026 abends sind die ersten drei Stufen umgesetzt:
maschinenlesbare Statusausgaben (remu-d49), Schirmvergleich mit `diff` und
`wait --changed` (remu-1p1) und der Haltemodus `start --hold` (remu-c6l).
Dazu am 06.12.2026: Fernzugriff über einen expliziten Socket und ssh-StreamLocal
(remu-2z1 mit .1 und .2), tmux-Kommandos (remu-2z1.3) und der Skriptmodus
`remu expect` (remu-ak5).

## Namenskandidaten (Bazaarat-Deck, 05.12.2026)

Gelesen aus dem CSV-Export des Bazaarat-Decks.

- Karte 73, Luchs, Ohtek ReeMu, "Die Sinne des Luchs finden immer eine Maus",
  positiv "extatisch erfahren". Kurz, sprechbar, im Umfeld frei; Kollision nur
  mit "Luch" (Bildschirmspiegelung, andere Schreibweise).
- Karte 55, Einsiedlerkrebs, Ohtek KrKr, "Wie man sich bettet, so liegt man",
  positiv "erfahren vorrausschauen". Bestes Bild für ein Gehäuse, das man
  mitnimmt; Ohtek-Name unsprechbar, also Tiername als Befehl (Abweichung).
- Karte 45, Krabbe, Ohtek EsKr, "Jeder Topf findet seinen Deckel", positiv
  "bewundernd rühmen". Kurz und frei, Bild schwächer.
- Karte 50, Schildkröte, Ohtek KrOh, "Schildkröten können dir mehr über den Weg
  erzählen als Hasen", positiv "erfahren vorrausschauen". Passt zu Verlauf und
  Replay, Befehl wäre lang oder müsste "kroh" heißen.

Empfehlung offen, Entscheidung bei Martin. Kein Name wird hier festgelegt.


## Stand 2026-12-08: was von den Messlücken zu ist

Dieser Abschnitt ist ein Nachtrag, keine Neumessung. Er hält fest, welche
Lücken aus der Messung vom 05.12. zwischenzeitlich geschlossen wurden und welche
weiter offen sind, damit der Text nicht als aktueller Befund gelesen wird.

Geschlossen (Epic remu-xh1, Commits 59144c6, ad09f92, 15f2d26, b9eea9f,
a5f8a2f, f06eac5):

- Verlauf lesbar: `screen --history`, `--from-line` und `tmux capture-pane -S`
  lesen jetzt auch Zeilen oberhalb des Schirms; die Ringgröße ist `REMU_HISTORY`.
- Die drei Kontrollzeichen `Ctrl-\`, `Ctrl-]` und `Ctrl-/` erreichen wieder das
  Kind (SIGQUIT, vim-Tagsprung, Rückgängig); `attach` schickt sie nicht mehr
  ungefragt in den Client. Das war die stille Falle bei `vim`.
- Die tmux-Aufrufe, die ein Harness tatsächlich fährt, laufen: `new-session -d
  -s`, `send-keys` (auch `-l`), `capture-pane -p -S -N`, `has-session`,
  `list-sessions`, `kill-session`, `wait-for`. Fenster- und Pane-Verben werden
  mit Exit 2 und Begründung abgelehnt statt halb beantwortet.
- `screen` als Symlink auf das Binary beantwortet `-dmS`, `-ls`,
  `-S name -X stuff|hardcopy|quit`.
- `attach` auf eine gestoppte Sitzung startet nicht mehr still neu: letzter
  Schirm, Exit-Code, Exit 3, Neustart nur mit `--restart`.
- Angehängtes `attach` mit gepipetem Input funktioniert (am 08.12. geprüft:
  `printf 'echo piped-ok\nexit\n' | remu attach s` endet mit 0). Der Befund
  „läuft in denselben Timeout" von Zeile 186 gilt nicht mehr; `AttachOptions`
  hat seit remu-xh1.2 eigene Stdin-/Stdout-Felder.

Weiter offen:

- Es gibt keinen tmux-Server und keine Fenster: ein Kommando, das sofort endet,
  beendet die Sitzung. Ein Harness, das ein Fenster „offen lassen" will, muss
  eine Shell oder einen langen Prozess starten.
- Kein Control-Mode (`-CC`) und kein Drahtformat; die Fläche ist die CLI.
- Der Schirm ist ein Modell, kein vollständiger Emulator (siehe README,
  „Current limitations").
