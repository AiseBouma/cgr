# {{TITLE}}

A desktop app made with cgr and cgr GUI Designer.

* `{{GUIFILE}}` is the design. Open this folder in cgr GUI Designer to change it; Save writes `gui/gui.cgr`,
  `frontend/src/gui.js` and `frontend/src/gui.css` from it (do not edit those).
* `gui/handlers.cgr` is yours: the event handlers of the GUI, as methods of `GUI`, and `App` for what the program
  keeps between events. The designer creates it once and later only appends handlers that are missing. `gui/` is one
  module of two files (`import "gui"`).
* `main.cgr` opens the window and attaches the GUI.

Run it with `cgrc app dev` (the first time it runs `npm install` in `frontend/`), build it with `cgrc app build`.
