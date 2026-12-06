# Login, an example made with cgr GUI Designer

A small sign-in window: a user name, a password, Remember me, and Sign in / Cancel. It was made with **New** in cgr
GUI Designer, designed there, and saved; only `gui/handlers.cgr` was written by hand.

## Run it

    cgrc app dev      # the first time it runs npm install in frontend/

The password is `cgr`.

## Look at it in the designer

Start cgr GUI Designer, choose **Open** and select this folder. The design is in `login.gui`. Try the **Colors** tab:
switch the theme to dark and the whole form follows, because its items use palette colours by name (`text.primary`,
`surface.default`, `border.default`, `status.error`, ...).

## What is where

| File | Made by |
| --- | --- |
| `login.gui` | The designer: the design |
| `gui/gui.cgr`, `frontend/src/gui.js`, `frontend/src/gui.css` | The designer, on every Save |
| `main.cgr`, `frontend/src/main.js`, `frontend/index.html`, `app.json` | The designer, with New |
| `gui/handlers.cgr` | You: the handlers |

`gui/` is one module of two files: the handlers in `gui/handlers.cgr` are methods of the generated `GUI`.
They show the generated API:

- **Getters** read what the user typed: `g.EditUser.getText()`, `g.CheckRemember.getChecked()`.
- **Setters** change the form: `g.LabelMessage.setCaption(...)`, `g.EditPassword.setText("")`,
  `g.GroupBox1.setEnabled(false)`, `g.ButtonCancel.setCaption("Close")`.
- **setStyle** with a theme variable gives the message a colour that suits light and dark:
  `g.LabelMessage.setStyle("color", "var(--wgd-status-success)")`.
- **Input checks** need no code: the user name and password are **Required** (with a Message of their own), and
  Sign in has **Check input**, so its handler only runs when both are filled in.
- **The menu bar** (MenuBar in the components panel): File > Sign in (Ctrl+Enter) shares the handler of Sign in, which
  therefore checks the fields with `g.validate()` itself, and File > Quit (Ctrl+Q) that of Cancel.
  `g.MenuSignIn.setEnabled(false)` greys it out once signed in.
- **Translations**: `translations/nl.txt` has the app in Dutch, the texts of the design, the menu bar and the handlers
  (Translate on the Project tab wrote it). It starts in Dutch on a Dutch system, or with Run in `nl` on the Project
  tab (`CGR_LANG=nl cgrc app dev`). Sentences with a value use `text.fill`, so a translation can put the value elsewhere.
- **g.app** is the `App` of `main.cgr`: it keeps the window, so Cancel can close it with `g.app.w.close()`.
- **showMessage** is a method of `GUI` of its own, next to the handlers.
