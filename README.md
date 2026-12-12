## zeropoint - a declarative GPU based windowing and widget toolkit with a modern and stylish flair

- Go based, leveraging opengl, vulkan etc
- Supports common ui widgets with styling of many options (borders, rounding, opacity, font, tints, css style styling)
- ui declared in go, with channels as communication for events.
- modals, visual polish (fades, smooth resizes)
- grid and flex layouts
- operating system or zeropoint window borders 
- scope for custom rendered components

Code that might be of use:
- Puddle (flex/css/grid code): ~/Projects/puddle

Also, consider how complex split views with multiple panes (a terminal) might be rendered in style:
- /home/april/Pictures/Screenshots/Screenshot_20261129_130353.png

Consider if something like GIO might provide a basis to build on.

## Status

Milestone 1 (a Wayland window with zeropoint-drawn borders, SDF rendering, shaped
text, flex/grid layout and a declarative API with events on channels) is in
place. See [DESIGN.md](DESIGN.md) for the architecture and roadmap.

```sh
go run ./cmd/zeropoint-demo
```

To try web pages on zeropoint's own engine, `zpbrowse` is a small browser
(address bar, back and forward, devtools on F12). Pages' scripts run on
zeropoint's JavaScript engine (`web/internal/js`); `-tags sobek` builds them
on sobek, the engine before it, while it's still kept:

```sh
go run ./cmd/zpbrowse https://example.com
```

For terminal panes (the `ghostty` package, on libghostty-vt), build with
`scripts/build.sh`, which builds libghostty-vt with Zig 0.17 the first time
and writes `bin/zeropoint-demo`, whose top pane is then a real shell.

For source code there's `CodeEditor` (and the read-only `CodeView`): line
numbers, tabs, indenting, and syntax colours as you type from the
`highlight` package (`.Syntax(highlight.For("go"))`, or `highlight.ForFile`
by a file's name or `#!` line), on chroma's lexers. A `TextArea` takes a
`Syntax` too, and stays prose: wrapped notes in markdown's colours, say.

Building needs the development files for libwayland-client, wayland-egl, EGL,
GLESv2 and xkbcommon. The first run indexes system fonts, which takes a few
seconds; later runs use a cache.

On macOS (12 or later) zeropoint uses AppKit and Metal, and needs nothing but
the Xcode command line tools (and Zig, for terminals): it links only the
system's frameworks. Menus there are the system's: context
menus, dropdown menus, a `Select`'s options and popovers that hold only a
`Menu` open as NSMenus (`ZP_NATIVE_MENUS=0` draws them instead). Scrolling
with a touchpad is elastic there, as the system's: past the end it
stretches and springs back (`ZP_ELASTIC_SCROLL=1` or `0` turns that on
or off anywhere). Where there's no Metal device (a VM without a GPU), or
with `ZP_RENDERER=gl`, it draws with OpenGL instead. There `scripts/build.sh` also writes
`bin/Zeropoint Demo.app`. To bundle your own app:

```sh
go run github.com/undefinedopcode/zeropoint/cmd/zeropoint-bundle \
	-name "My App" -id com.example.myapp -icon icon.png bin/myapp
```

Screen readers and voice control see zeropoint's widgets: VoiceOver and
Voice Control through NSAccessibility on macOS, Orca and the other AT-SPI
clients over D-Bus on Linux. They're described once something asks, as
buttons, fields, lists and the rest, with their labels, values and states;
pressing, focusing and setting values go through as the keyboard would. An
app's own controls built from boxes can say what they are with
`Role`, `Label` and `Description`, and `Heading` marks headings.
`NO_AT_BRIDGE=1` keeps an app off the accessibility bus, as with GTK, and
`ZEROPOINT_A11Y_AUDIT=1` logs each control shown without a name.
