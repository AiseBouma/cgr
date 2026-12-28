// The page: the form calls the cgr method App.greet (see bindings.js), and the program sends the event "count".
const $ = (id) => document.getElementById(id);

$('form').addEventListener('submit', async (e) => {
  e.preventDefault();
  try {
    $('answer').textContent = await App.greet($('name').value);
  } catch (err) {
    $('answer').textContent = err.message;
  }
});

cgr.on('count', (n) => { $('count').textContent = n; });
