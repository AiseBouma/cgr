// The page of cgr notes: the buttons call methods of the cgr struct App (bindings.js), typing sends the event
// "changed", and the program sends "status", "stats" and "clock" back.
const $ = (id) => document.getElementById(id);

async function show(doc) {
  $('text').value = doc.text;
  $('file').textContent = doc.path || '(new note)';
}

async function run(action) {
  try {
    const doc = await action();
    if (doc) show(doc);
  } catch (e) {
    $('status').textContent = e.message;
  }
}

$('open').onclick = () => run(() => App.open());
$('save').onclick = () => run(() => App.save());
$('saveAs').onclick = () => run(() => App.saveAs());
$('text').oninput = () => cgr.emit('changed', $('text').value);

cgr.on('status', (msg) => { $('status').textContent = msg; });
cgr.on('stats', (s) => { $('stats').textContent = s.words + ' words, ' + s.lines + ' lines'; });
cgr.on('clock', (t) => { $('clock').textContent = t; });
cgr.on('doc', show);   // a note opened from the menu or dropped on the window

App.current().then(show);
