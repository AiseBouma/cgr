import './style.css'
import './bindings.js' // App: the methods of the cgr program (written by cgrc)

const form = document.getElementById('form')
const answer = document.getElementById('answer')

form.addEventListener('submit', async (e) => {
  e.preventDefault()
  try {
    answer.textContent = await App.greet(document.getElementById('name').value)
    answer.className = ''
  } catch (err) {
    answer.textContent = err.message
    answer.className = 'error'
  }
})

cgr.on('count', (n) => {
  document.getElementById('count').textContent = n
})
