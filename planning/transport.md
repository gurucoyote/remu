# Transport und Fernzugriff

Status: Entwurf, 06.12.2026. Drei Schritte beschlossen und im Tracker unter
den unten genannten Kennungen. Der Control-Mode-Nachbau bleibt eine Idee ohne
Ticket.

## Anlass

Drei Fragen von Martin am 06.12.2026: Wie macht tmux das heute, was davon taugt
uns; remu soll über Netze hinweg (ssh-Tunnel) nutzbar sein und das von Anfang an
berücksichtigen; wäre ein tmux-Kompatibilitätsmodus sinnvoll, so dass man mit
tmux auf einen remu-Share zugreift.

## Was tmux heute macht (geprüft am 06.12.2026)

- tmux 3.6a auf diesem Rechner (`tmux -V`).
- Ein Serverprozess pro Socket. `-S` wählt den Pfad, ohne Angabe liegt er unter
  `/tmp/tmux-<uid>/default`.
- Client und Server sprechen ein internes, binäres Protokoll. Die Binärdatei
  enthält den Satz "protocol version mismatch (client %d, server %u)" (geprüft
  mit `strings /usr/bin/tmux`). Es gibt keine Spezifikation; ein fremder Client
  müsste die Version mitbauen.
- Netzwerk ist nicht eingebaut. Der Socket ist ein Unix-Socket, der Transport
  ist ssh davor (`ssh host tmux attach`).
- Die Maschinenschnittstelle ist der Control Mode (`-CC`). Mitschnitt über einen
  echten PTY am 06.12.2026, ein Pane, ein Befehl (Zeilen gekürzt):
  `%begin 1796545038 277 0`, `%session-changed $0 probe`,
  `%output %0 HALLO\015\012`, `%end 1796545038 277 0`, `%exit`, eingefasst in
  `ESC P 1000 p ... ESC \`.
  Also nummerierte Befehlsblöcke mit Anfang und Ende, dazwischen Ereigniszeilen,
  Ausgabe escaped und je Pane.
- Grenzen dieser Prüfung: vier Sekunden, ein Pane, ein Befehl, keine Aussage
  über alle Ereignistypen (Layout, Alerts, Paste).

## Was remu heute macht

- Steuerkanal: Unix-Socket, `DialControl` = `net.Dial("unix", pfad)`. Adresse
  aus `XDG_CACHE_HOME/remu/sessions/<name>/control.sock`.
- Meldungen: JSON-Zeilen, ein Objekt pro Zeile (`json.Encoder`/`Decoder`). Nach
  dem Handshake bekommt ein Attach rohe Bytes.
- Daneben lesen viele Befehle die Dateien im Sessionordner: `SessionRunning`
  (start, new, kill, rm, clear), `session.json` (kill, screen, wait, status,
  list, replay), das Verzeichnis selbst (list).
- Daraus folgt: der Socket ist die Adresse, der Ordner ist der Katalog. Ein
  weitergeleiteter Socket allein trägt nur die Befehle, die ohne lokalen Ordner
  auskommen.

## Folgerungen

1. Adresse entkoppeln. Ein Schalter für den Socket-Pfad (und damit für den
   Sitzungsordner) plus die Regel, dass ein Befehl den Daemon fragt, bevor er
   Dateien liest. Status, Screen und Wait tun das schon; ihre Antworten müssen
   dieselben Felder tragen wie die Metadaten (`exit_code`, `held`).
2. ssh ist der Transport. OpenSSH 10.0p2 hier kann StreamLocal-Forwarding,
   also `ssh -L <lokal.sock>:<fern.sock>` und `-R` umgekehrt. Kein TCP-Listener
   im Daemon: der Unix-Socket mit Dateirechten bleibt die Sicherheitsgrenze.
   Grenze: das Pfadlimit von etwa 107 Byte gilt auf beiden Seiten.
3. tmux-Kompatibilität als Kommandos, nicht als Protokoll. Die meistgenutzten
   tmux-Befehle haben in remu schon ein Gegenstück: send-keys -> `send`,
   capture-pane -> `screen`, has-session -> `status`, kill-session -> `kill`,
   wait-for -> `wait --text`. Ein Wrapper, der tmux-Syntax auf remu abbildet,
   bringt einem Agenten mehr als ein Wire-Proxy.
4. Control Mode bleibt Idee. Wenn ein iTerm2-artiger Client oder ein Editor
   angebunden werden soll, ist das Zeilenformat aus dem Mitschnitt nachbaubar;
   es braucht ein eigenes Ticket, keines der drei hier deckt es ab.

## Entscheidungen

- Kein TCP-Listener im Daemon, solange ssh verfügbar ist. Wer später ohne ssh
  durch einen Port-Tunnel will, bekommt ein eigenes Ticket mit Token und
  Bindung an 127.0.0.1.
- Kein Nachbau des tmux-Wire-Protokolls. Version verriegelt, Format intern,
  Server erwartet Panes, Layouts und Keybindings.
- Reihenfolge: erst Adresse entkoppeln, dann ssh prüfen und dokumentieren, dann
  die Aliasnamen. Die Aliasnamen brauchen die Entkopplung nicht, hängen aber an
  derselben Clientfläche und laufen als letzter Schritt.

## Tickets

- remu-2z1.1: Adresse entkoppeln und Befehle über den Daemon fragen
- remu-2z1.2: Fernzugriff per ssh-StreamLocal prüfen und dokumentieren
- remu-2z1.3: tmux-Kommandos auf remu abbilden

## Stand

remu-2z1.1 ist umgesetzt: `--socket` und `REMU_SOCKET` setzen die Adresse, die
übrigen Dateien werden neben dem Socket gesucht, und status, screen, send, wait
und attach antworten aus dem Daemon, auch ohne Metadaten.

remu-2z1.2 ebenfalls: mit einem Wegwerf-sshd auf 127.0.0.1:2244 sind `-L` und
`-R` am echten ssh geprüft (Status, Screen, Send, Wait, Diff, List über die
weitergeleitete Socketdatei). Zwei gemessene Bedingungen stehen im README: die
Rückrichtung braucht `AllowStreamLocalForwarding all` (mit `AllowTcpForwarding
local` verweigert sshd den Remote-Bind), und der Client braucht
`StreamLocalBindUnlink=yes`. Das Pfadlimit von etwa 107 Byte ist gemessen; `start`
nennt bei einem Bind-Fehler jetzt die Zeile aus `daemon.log`.

remu-2z1.3 ebenso: `remu tmux <verb>` bildet send-keys, capture-pane,
has-session, kill-session und wait-for auf die gleichnamigen remu-Aufrufe ab,
mit tmux-Exitcodes 0/1 (2 für Aufruffehler) statt 2/3/4/5. Kein tmux-Protokoll,
keine Panes; die Abbildungstabelle und das absichtlich Fehlende stehen im README.
Damit sind alle drei Schritte dieses Dokuments umgesetzt; als Idee offen bleiben
nur Control Mode und ein tmux-Client gegen den Daemon.

## Offene Fragen

Beantwortet am 06.12.2026: der Alias ist ein eigener Unterbaum `remu tmux
<verb>` (remu-2z1.3), und `list` liest mit `--socket` den Daemon, der Name kommt
von dort; `kill` und `rm` bleiben wirtsgebunden und sagen das (README,
Abschnitt Socket address and forwarding).

Noch offen:

- Ob `list` über eine Weiterleitung mehr zeigen soll als die eine Sitzung hinter
  diesem Socket; heute ist genau das die ehrliche Antwort aus einem fremden
  Ordner.
- Ob `kill` und `rm` je über eine Weiterleitung gehen sollen; dafür bräuchte der
  Daemon Befehle, die heute nur der Wirt ausführt.
