# Getting started {#start}

This guide takes you from a fresh machine to a running cgr program and a desktop app made with the cgr GUI Designer,
on Linux or on Windows. Follow the chapter for your system; the last chapter, on your first app with the designer and
what comes next, is the same for both.

## What is in the bundle {#bundle}

The release bundle (`cgr-0.9.11-linux-x86_64.tar.gz` or `cgr-0.9.11-windows-x86_64.zip`) contains:

| File | What it is |
|---|---|
| `cgrc` (`cgrc.exe` on Windows) | the cgr compiler and its tools: build, `test`, `fmt`, `doc`, `get`, `app` |
| `cgr-gui-designer` (`.exe`) | the cgr GUI Designer, a drag-and-drop designer for cgr desktop apps |
| `cgr-getting-started.pdf` | this guide |
| `cgr-manual.pdf` | the cgr Programmer's Manual: the language, the standard library and the tools |
| `cgr-designer-manual.pdf` | the cgr GUI Designer Manual |
| `cgr-0.9.11.vsix` | the cgr extension for Visual Studio Code |
| `LICENSE` | the license |

`cgrc` translates a cgr program into C and has a C compiler turn that into a normal executable, so besides the bundle
you need a C compiler with a few libraries. Desktop apps (and the designer) also need a web view: WebKitGTK on Linux,
the Microsoft Edge WebView2 Runtime on Windows. Projects made with the designer have a web page as their interface,
which is built with Node.js.

| | Linux | Windows |
|---|---|---|
| C compiler | gcc (or clang) | gcc of MinGW-w64, from MSYS2 |
| libraries | WebKitGTK, OpenSSL, zlib (development packages) | OpenSSL, zlib (MSYS2 packages) |
| web view | WebKitGTK | WebView2 Runtime (part of Windows 10 and 11) |
| Node.js | 20 or later, with npm | 20 or later, with npm |

# Linux {#linux}

## Install the tools {#linux-tools}

The bundle is built for 64-bit Linux on x86-64, on Ubuntu 24.04: `cgrc` and the designer need a C library (glibc) at
least as new as that one, and zlib: Ubuntu 24.04, Debian 13, Fedora 40 or newer. The designer also needs WebKitGTK 4.1.

On **Ubuntu and Debian**:

```sh
sudo apt update
sudo apt install build-essential pkg-config libwebkit2gtk-4.1-dev libssl-dev zlib1g-dev gdb
```

On **Fedora**:

```sh
sudo dnf install gcc pkgconf-pkg-config webkit2gtk4.1-devel openssl-devel zlib-devel gdb
```

gcc and the development packages are what `cgrc` needs to compile programs: WebKitGTK for desktop apps, OpenSSL for
programs that use TLS (every program that imports `http`), zlib for `gzip` and `zip`. gdb is only for debugging in
VS Code.

**Node.js.** The designer's projects need Node.js 20 or later with npm. Check what you have with `node --version`. The
`nodejs` package of Ubuntu 24.04 is version 18, which is too old: install the current LTS version from
<https://nodejs.org> (the download page also shows how to install it with a package manager, nvm or NodeSource).

## Install cgrc and the designer {#linux-install}

Unpack the bundle and put its folder on your `PATH`; the designer finds `cgrc` there.

```sh
tar xzf cgr-0.9.11-linux-x86_64.tar.gz
mv cgr-0.9.11-linux-x86_64 ~/cgr
echo 'export PATH="$HOME/cgr:$PATH"' >> ~/.bashrc
```

Open a new terminal (or run `source ~/.bashrc`) and check:

```sh
cgrc version
cgrc app doctor
```

`cgrc version` prints `cgrc for cgr 0.9 (linux/amd64)`. `cgrc app doctor` checks the C compiler, WebKitGTK, OpenSSL,
zlib and Node.js, and for everything that is missing it says what to install. It should end with
`everything needed is there`.

## Your first program {#linux-hello}

Make a folder with a file `hello.cgr`:

```cgr
func main() {
    println("Hello, world!")
}
```

and run it:

```sh
cgrc -run hello.cgr
```

`cgrc` writes `hello.c`, compiles it into the executable `hello` and runs it. `cgrc hello.cgr` only builds it; run it
with `./hello`.

## Start the designer {#linux-designer}

Start the designer from a terminal:

```sh
cgr-gui-designer &
```

To get it in the menu of your desktop, make a file `~/.local/share/applications/cgr-gui-designer.desktop` (replace
`/home/you` by your home folder):

```
[Desktop Entry]
Type=Application
Name=cgr GUI Designer
Exec=/home/you/cgr/cgr-gui-designer
Icon=/home/you/cgr/cgr-gui-designer.png
Terminal=false
Categories=Development;
```

Continue with *Your first app with the designer* below.

# Windows {#windows}

## Install MSYS2 and the C compiler {#windows-msys2}

cgr uses the C compiler of MinGW-w64 on Windows. The easiest way to get it, with the libraries that cgr programs use,
is MSYS2.

1. Download the installer from <https://www.msys2.org> and run it. Keep the default folder, `C:\msys64`.
2. When the installer is done, it opens an MSYS2 window. Close it, and open **MSYS2 UCRT64** from the Start menu (the
   one called *UCRT64*: it matters, see below).

In the MSYS2 UCRT64 window, bring MSYS2 up to date. The command may close the window when it is done; then open
**MSYS2 UCRT64** again and repeat it until it says there is nothing to do:

```sh
pacman -Syu
```

Then install gcc and the libraries:

```sh
pacman -S --needed mingw-w64-ucrt-x86_64-gcc mingw-w64-ucrt-x86_64-openssl mingw-w64-ucrt-x86_64-zlib
```

gcc is required; OpenSSL is needed for programs that use TLS (every program that imports `http`), zlib for `gzip` and
`zip`. For debugging in VS Code, also install gdb: `pacman -S --needed mingw-w64-ucrt-x86_64-gdb`.

Finally, put `C:\msys64\ucrt64\bin` on the `PATH`: open *Settings*, search for *environment variables*, choose
**Edit the system environment variables** (or *Edit environment variables for your account*), select `Path`,
**Edit**, **New**, type `C:\msys64\ucrt64\bin` and press **Move Up** until it is at the top. Press **OK** in every
window.

**The libraries belong to one gcc.** `pacman` installs OpenSSL and zlib into `C:\msys64\ucrt64`, and only the gcc in
`C:\msys64\ucrt64\bin` finds them. If another gcc comes first on the `PATH` (a stand-alone MinGW-w64, or the gcc of
another MSYS2 environment such as `mingw64`), programs that use `http`, `gzip` or `zip` fail with
`fatal error: zlib.h: No such file or directory`. That is why `C:\msys64\ucrt64\bin` goes to the top of the `PATH`.

## Install Node.js and check WebView2 {#windows-node}

**Node.js.** The designer's projects need Node.js 20 or later with npm. Download the LTS version from
<https://nodejs.org> and install it with the default options (they put `node` and `npm` on the `PATH`).

**WebView2.** Desktop apps and the designer show their window with the Microsoft Edge WebView2 Runtime. Windows 10 and
11 already have it. If `cgrc app doctor` (below) reports it missing, install it from
<https://developer.microsoft.com/microsoft-edge/webview2>.

## Install cgrc and the designer {#windows-install}

1. Unpack `cgr-0.9.11-windows-x86_64.zip` (right-click, **Extract All…**) and move the folder
   `cgr-0.9.11-windows-x86_64` to, for example, `C:\cgr`.
2. Add `C:\cgr` to the `PATH` as you did for MSYS2 (it can go below `C:\msys64\ucrt64\bin`). The designer finds
   `cgrc.exe` on the `PATH`.

Open a **new** Command Prompt or PowerShell window (one that was already open does not see the new `PATH`) and check:

```bat
cgrc version
gcc --version
cgrc app doctor
```

`cgrc version` prints `cgrc for cgr 0.9 (windows/amd64)`, and `gcc --version` should show a gcc *Built by MSYS2
project*. `cgrc app doctor` checks the C compiler, the Windows headers, windres, WebView2, OpenSSL, zlib and Node.js,
and for everything that is missing it says what to install. It should end with `everything needed is there`. If it
says that a library is installed for another gcc, the wrong gcc comes first on the `PATH` (see above).

## Your first program {#windows-hello}

Make a folder, for example `C:\Users\you\cgr-hello`, with a file `hello.cgr` (Notepad will do; choose *All files* when
you save, so that it does not become `hello.cgr.txt`):

```cgr
func main() {
    println("Hello, world!")
}
```

In a Command Prompt in that folder:

```bat
cgrc -run hello.cgr
```

`cgrc` writes `hello.c`, compiles it into `hello.exe` and runs it. The program is linked statically: `hello.exe` runs
on other Windows machines without MSYS2.

## Start the designer {#windows-designer}

Double-click `cgr-gui-designer.exe` in `C:\cgr` (right-click it, **Show more options**, **Send to**, **Desktop** for a
shortcut). The program is not signed, so the first time Windows may show *Windows protected your PC*: press
**More info** and **Run anyway**.

# Your first app, and further {#both}

## Your first app with the designer {#first-app}

1. In the designer, choose **File › New** (Ctrl+N). Choose a folder and type a name, for example `hello`. The designer
   makes a complete cgr app project in that folder: `main.cgr`, the generated GUI code and a web frontend.
2. Drag a few items from the components on the left onto the GUI in the middle (a label, a text field, a button) and
   change their properties on the right.
3. Press **F5** (Run). The designer saves the design and starts `cgrc app dev` in the project. The output appears below
   the GUI, and after a moment your app opens in its own window. The first run takes longer: it installs the
   frontend's packages with npm.
4. Press **Shift+F5** to stop the app.

The handlers of the items (what happens when the button is pressed) are cgr code, which you write in Visual Studio
Code; the *cgr GUI Designer Manual* shows how, step by step.

To make a program you can give to others, run `cgrc app build` in the project folder: it builds the frontend and the
program into `build/` (on Windows an `.exe` with your icon and version information, without a console window).

## Next steps {#next}

* **Learn the language.** The *cgr Programmer's Manual* (`cgr-manual.pdf`) starts with a tour of the language and has
  the reference of every module of the standard library. `cgrc doc <module>` shows the same documentation in the
  terminal, for example `cgrc doc strings`.
* **Design apps.** The *cgr GUI Designer Manual* (`cgr-designer-manual.pdf`) describes all items, layout, menus,
  colors and fonts, and the code the designer generates.
* **Use an editor.** Visual Studio Code with the cgr extension shows errors while you type, completes names, formats on
  save, and runs and debugs programs with F5 (with gdb). Install the extension from the bundle: in VS Code, open the
  Extensions view, choose **…** (Views and More Actions) › **Install from VSIX…** and pick `cgr-0.9.11.vsix`, or
  run `code --install-extension cgr-0.9.11.vsix` in the bundle's folder. It finds `cgrc` on the `PATH`.
* **The tools.** `cgrc test` runs the tests in `*_test.cgr` files, `cgrc fmt -w` formats source code, `cgrc get` adds
  packages, and `cgrc app new` makes a desktop app without the designer.

## When something does not work {#trouble}

| Problem | What to do |
|---|---|
| `cgrc: command not found` or *'cgrc' is not recognized* | the bundle's folder is not on the `PATH`, or the terminal was opened before you changed it: open a new one |
| `fatal error: zlib.h` or `openssl/ssl.h: No such file or directory` | Linux: install `zlib1g-dev` / `libssl-dev`. Windows: install the MSYS2 packages, and put `C:\msys64\ucrt64\bin` first on the `PATH` |
| the designer says it cannot find `cgrc` | put the folder with `cgrc` on the `PATH` and start the designer again |
| the designer does not start on Linux (`libwebkit2gtk-4.1.so.0: cannot open shared object file`) | install WebKitGTK 4.1 (see *Install the tools*); older distributions cannot run the bundled designer |
| **F5** in the designer stops with an npm error | install Node.js 20 or later (`node --version`) |

`cgrc app doctor` is the first thing to run in each case: it checks everything a desktop app needs and says what is
missing.
