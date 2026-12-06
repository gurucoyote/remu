# Windows-Port: Entwurfsnotiz

Stand: 06.12.2026. Diese Notiz hält fest, was ein Windows-Bau von remu
braucht und was er nicht kann. Sie ist keine Zusage und kein Plan mit Daten;
sie sammelt die Stellen, die im Code wirklich Unix annehmen, und die
Entscheidungen, die vor einem Anfang fallen müssen.

## Warum überhaupt

Das Zielbild, das den Ausschlag gab: ein Programm in einer cmd-Konsole unter
Windows Terminal, ein Mensch und ein Agent in derselben Sitzung, der Agent tippt
echte Tastatureingaben. Genau das kann remu unter Unix schon; unter Windows
fehlt dafür die Pseudokonsole.

## Was heute bricht

Ein `GOOS=windows go build ./...` scheitert an drei Stellen, alle in
`internal/session`:

- `liveness_other.go:14`: `syscall.Kill(pid, 0)` für die Lebendprüfung.
- `runtime.go:165`: Abbau des Kindes über `syscall.Kill(-pid, SIGKILL)`.
- `runtime.go:670`: Größenänderung meldet dem Kind `SIGWINCH`.

Dazu kommen vier Kills im Befehl `kill` (`internal/app/kill.go:81, 100, 109,
112`), `signal.NotifyContext(SIGTERM, SIGINT)` in `runtime.go:128`, und die
PTY-Schicht: `creack/pty` hat für Windows nur einen Stub, benutzt wird es in
`runtime.go:220` (`pty.StartWithSize`) und `runtime.go:669` (`pty.Setsize`).

Rechte: `os.Chmod(0o600)` auf Socket (`runtime.go:380`) und Metadaten
(`meta.go:74`) trägt unter Windows praktisch nichts; Schutz geht dort über
ACLs.

Tests: weit über zwanzig Stellen nehmen Unix an, nicht nur `/bin/sh`, `vim`,
`less` und `/tmp`, sondern auch `syscall.Kill` direkt.

## Was schon passt

- Der Unix-Socket: `net` unterstützt AF_UNIX auch unter Windows
  (`unixsock_posix.go` trägt `windows` im Build-Tag), Win10 ab 1803 hat es im
  Kernel. Zwei Stellen: `runtime.go:363` (Listen) und `control.go:22` (Dial).
  Die 107-Byte-Grenze für den Pfad bleibt.
- Alles Rechnen: Bildschirmmodell, Aufzeichnung, Replay, Protokoll, RPC. Deshalb
  ist ein Port überhaupt vertretbar.
- Kein flock im Code; die Ein-Daemon-Sperre hängt am Socket, nicht an einer
  Dateisperre.

## Der eigentliche Brocken: ConPTY

Windows bietet seit 1809 ConPTY. Das ist kein PTY im Unix-Sinn, sondern
`CreatePseudoConsole` plus ein Attribut beim Prozessstart
(`PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE`).

Geprüft: Go 1.25.7 hat in `syscall.SysProcAttr` kein Feld `PseudoConsole`.
Mit Bordmitteln lässt sich also kein Kind an eine ConPTY hängen. Es braucht eine
Bibliothek, die `CreateProcess` selbst aufruft:

- `github.com/UserExistsError/conpty`: eigenes `CreateProcess`, `Resize`,
  `Wait` mit Exitcode.
- `github.com/charmbracelet/x/conpty`: dieselbe Richtung, `Resize` und
  `Size`.
- `github.com/aymanbagabas/go-pty`: eine Schnittstelle für Unix-PTY und ConPTY,
  Credits an creack/pty und hcsshim. Vor einem Einsatz ist zu klären, ob sie
  ohne gepatchte Go-Version auskommt.

Empfehlung: nicht creack/pty ersetzen, sondern ein eigenes kleines Paket
`internal/ptyx` mit zwei Bauformen hinter einer Schnittstelle:

    Start(cmd, rows, cols) (Session, error)
    Session: Read, Write, Resize, Close, Wait

Damit bleibt der Unix-Pfad unangetastet, und die zwei vorhandenen Aufrufstellen
plus die Größenänderung sind die einzige Naht.

## Die übrigen Baustellen

Prozessbaum statt Prozessgruppe. Windows kennt kein `setsid` und kein
`kill(-pid)`. Kind und Enkel gehören in ein Job Object; beendet wird das Job,
sonst bleiben `cmd.exe` und seine Kinder stehen. `internal/app/kill.go` bekommt
dafür eine plattformabhängige Fassung, so wie `liveness` sie schon hat.

Strg-C und Signale. Nicht `GenerateConsoleCtrlEvent`, sondern das Steuerzeichen
`\x03` in die ConPTY-Eingabe schreiben. Das ist genau, was ein Mensch tippt, und
braucht keine gemeinsame Konsole.

Lebendprüfung. `OpenProcess` plus `GetExitCodeProcess`, Status `STILL_ACTIVE`.
Zombies gibt es dort nicht; dieser Teil wird einfacher als unter Linux, nicht
schwerer.

Transport und Rechte. Zwei Wege:

1. AF_UNIX behalten und die Rechte über eine ACL setzen (SDDL über `x/sys`).
2. Benannte Pipes über `go-winio`, also `\\.\pipe\remu-<sitzung>`, mit
   Zugriffsrechten pro Benutzer.

Empfehlung: Pipes. Sie sind unter Windows das, was der Unix-Socket hier ist, und
bringen die Rechte mit, statt sie nachzurüsten. Preis: der Transport bekommt
eine zweite Bauform, und `--socket` (ein Pfad) muss unter Windows ein Pipe-Name
sein.

Cache-Pfad. `os.UserCacheDir` liefert `%LOCALAPPDATA%`; XDG gilt dort nicht.
`DefaultBaseDir` ist schon so gebaut, dass es ohne XDG funktioniert.

Das Kind. Ohne `SHELL` gibt es keinen Sinn; unter Windows ist der Vorgabewert
`COMSPEC`, also `cmd.exe`. Terminalabfragen (DA2, OSC 10/11, CSI 6n) beantwortet
remu weiter selbst; ConPTY liefert einen VT-Strom, den das Bildschirmmodell
versteht.

Tests. Ein `windows-latest`-Job mit `cmd.exe` und PowerShell statt `sh`;
Unix-Tests sauber überspringen, nicht mit Fehlschlägen. Die vim- und
less-Batterien bleiben Unix.

## Grenzen, die bleiben

- ConPTY ist keine Terminalemulation für das Kind: Programme sehen eine Konsole,
  keine Unix-TTY. Manche TUIs verhalten sich anders.
- Was remu aufzeichnet, ist der von conhost erzeugte Strom, nicht Byte für Byte
  das, was das Programm geschrieben hat. Replay bleibt brauchbar, ist aber nicht
  identisch mit dem Unix-Fall.
- Maus und einzelne Tastenkombinationen sind eingeschränkt.
- Keine Einsperrung. Landlock ist Linux; unter Windows bräuchte es AppContainer
  oder eine eigene Sandbox. Ein Agent mit echter Eingabe in einer Windows-Konsole
  ist dort ein offenes Fenster. Das muss in der Dokumentation stehen, bevor
  jemand Windows-Betrieb anbietet.

## Aufwand, grob

- PTY-Abstraktion mit ConPTY: zwei bis drei Tage.
- Job Objects und Beenden: ein Tag.
- Transport mit Pipes und ACL: ein Tag.
- Lebendprüfung: ein halber Tag.
- Tests und CI: zwei Tage.

Realistisch eineinhalb bis zwei Wochen, mit den Überraschungen, die ein fremdes
Betriebssystem mitbringt. Prüfbar ist das nur auf einem Windows-Runner oder
einem echten Windows-Rechner, nicht aus dieser Umgebung heraus.

## Offene Entscheidungen

1. Pipes oder AF_UNIX mit ACL.
2. Eigene dünne ConPTY-Anbindung oder eine Bibliothek mit Unix und Windows
   zusammen.
3. Ob Windows überhaupt ein Ziel ist oder ob WSL2 der Weg bleibt: dort läuft das
   Linux-Binary, und das ist heute getestet.

## Nicht Teil dieser Notiz

Ein Windows-Betrieb ändert nichts an der Unix-Fassung. Die bleibt der
Referenzpfad, und die Tests, die heute grün sind, bleiben es.

Die verwandte Frage, wie ein Kind überhaupt eingesperrt wird, liegt außerhalb:
Landlock in akmesh (`acmesh-ztjc`) und die geplante gemeinsame Policy-Bibliothek
sind Linux-Themen. Für Windows gibt es dafür noch keinen Entwurf.
