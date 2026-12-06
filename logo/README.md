# The cgr logo

* `cgr.png` (1024×1024), `cgr-512.png`, `cgr-256.png`, `cgr-128.png`: the logo with transparent corners.
* `cgr.ico`: 16 to 256 pixels, for Windows. `cgrc.rc` puts it into `cgrc.exe`; after changing the icon, rebuild the
  resource that Go links into the Windows build:

      x86_64-w64-mingw32-windres -O coff -i logo/cgrc.rc -o cmd/cgrc/rsrc_windows_amd64.syso

`designer.png`, `designer-256.png` and `designer.ico` are the logo of the GUI designer (the cigar with a pen); copies
are `designer/appicon.png`, `designer/appicon.ico` and `designer/frontend/src/assets/logo.png`.

The cgr logo is also the icon of the VS Code extension and of `.cgr` files (`editors/vscode/images`), and it is on the
cover of the manual and next to "About this manual"; the designer's logo is at the start of its chapter.
