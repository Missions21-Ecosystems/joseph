// Small helpers for the message box. Everything works without them, except
// pasting a photo.
document.addEventListener('DOMContentLoaded', () => {
  for (const form of document.querySelectorAll('form.compose')) {
    const box = form.querySelector('textarea'), photos = form.querySelector('input[type=file]')
    const previews = form.querySelector('.previews')
    const draft = 'draft ' + location.pathname

    // Approving something reloads the page; what was being typed stays.
    box.value ||= sessionStorage.getItem(draft) || ''
    box.addEventListener('input', () => sessionStorage.setItem(draft, box.value))
    form.addEventListener('submit', e => {
      if (!box.value.trim() && !photos.files.length) { e.preventDefault(); box.focus(); return }
      sessionStorage.removeItem(draft)
      form.querySelector('.send').disabled = true
    })
    window.addEventListener('pageshow', () => { form.querySelector('.send').disabled = false })
    box.addEventListener('keydown', e => {
      if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); form.requestSubmit() }
    })

    const show = () => {
      previews.replaceChildren(...[...photos.files].map((f, i) => {
        const b = document.createElement('button'), img = document.createElement('img')
        img.src = URL.createObjectURL(f)
        img.onload = () => URL.revokeObjectURL(img.src)
        img.alt = f.name
        b.type = 'button'
        b.title = b.ariaLabel = 'Remove ' + f.name
        b.append(img)
        b.onclick = () => set([...photos.files].filter((_, j) => j !== i))
        return b
      }))
      previews.hidden = !photos.files.length
    }
    const set = files => {
      const t = new DataTransfer()
      files.slice(0, 5).forEach(f => t.items.add(f))
      photos.files = t.files
      show()
    }
    photos.addEventListener('change', show)
    const take = (e, data) => {
      const files = [...data.files].filter(f => f.type.startsWith('image/'))
      if (files.length) { e.preventDefault(); set([...photos.files, ...files]) }
    }
    box.addEventListener('paste', e => take(e, e.clipboardData))
    form.addEventListener('dragover', e => e.preventDefault())
    form.addEventListener('drop', e => take(e, e.dataTransfer))
  }

  // Start in the folder used last.
  const where = document.getElementById('where')
  if (where) {
    const last = localStorage.getItem('folder')
    if (last && [...where.options].some(o => o.value === last) && last !== where.value) {
      where.value = last
      where.dispatchEvent(new Event('change', { bubbles: true }))
    }
    where.form.addEventListener('submit', () => localStorage.setItem('folder', where.value))
  }

  // Follow the conversation while its end is in view.
  const scroll = document.querySelector('.scroll')
  if (scroll) {
    let follow = true
    const down = () => { if (follow) scroll.scrollTop = scroll.scrollHeight }
    scroll.addEventListener('scroll', () => { follow = scroll.scrollHeight - scroll.scrollTop - scroll.clientHeight < 80 })
    new MutationObserver(down).observe(scroll, { childList: true, subtree: true, characterData: true })
    down()
  }
})
