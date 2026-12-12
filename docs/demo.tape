# The README demo, played against the fake daemon (see AGENTS.md, "Demo"):
#
#   go run ./internal/cmd/fakedocker -addr 127.0.0.1:2399 -df-delay 1s &
#   go build -o "$TMPDIR/ballast" . && PATH="$TMPDIR:$PATH" vhs docs/demo.tape
#
# Restart the fake before each recording: the cleanup changes its state.

Output docs/demo.gif

Set Shell bash
Set FontSize 16
Set Width 1200
Set Height 520
Set Padding 16
Set TypingSpeed 60ms
Set Theme "Catppuccin Mocha"

Hide
Type "export PS1='$ '" Enter
Type "clear" Enter
Show

Type "ballast --host tcp://127.0.0.1:2399" Sleep 300ms Enter
Sleep 3s

# browse: open the images, details pane
Enter Sleep 1.5s
Down 2 Sleep 800ms
Tab Sleep 2s
Tab Sleep 500ms
Escape Sleep 1s

# group by compose project
Type "g" Sleep 2s
Type "g" Sleep 1s

# problems
Type "!" Sleep 2.5s
Escape Sleep 1s

# quick cleanup: stopped containers
Type "c" Sleep 1.5s
Down 3 Sleep 800ms
Enter Sleep 2.5s
Type "y" Sleep 3s
Escape Sleep 3s

