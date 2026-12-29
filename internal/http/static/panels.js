// The Agents view's panels: drag an edge to resize, past the end to hide, and
// double-click it to reset, as in VS Code. Loaded before the page is drawn, so
// it never jumps.
(() => {
  const root = document.documentElement, wide = () => innerWidth > 720
  const panels = {
    side: { min: 200, max: () => innerWidth * 0.4, usual: () => 280 },
    right: { min: 220, max: () => innerWidth * 0.6, usual: () => innerWidth * 0.31 },
  }
  let kept = {}
  try { kept = JSON.parse(localStorage.getItem('panels')) || {} } catch { /* start fresh */ }
  const save = () => localStorage.setItem('panels', JSON.stringify(kept))

  const hidden = name => root.classList.contains('no-' + name)
  const draw = name => {
    const p = panels[name], k = kept[name] || {}
    const w = Math.max(p.min, Math.min(p.max(), k.width || p.usual()))
    root.style.setProperty('--' + name, Math.round(w) + 'px')
    root.classList.toggle('no-' + name, k.hidden ?? (name === 'right' && innerWidth < 1100))
    for (const b of document.querySelectorAll('[data-panel=' + name + ']')) b.ariaExpanded = String(!hidden(name))
    const sash = document.querySelector('[data-sash=' + name + ']')
    if (sash) sash.ariaValueNow = hidden(name) ? 0 : Math.round(w)
  }
  const set = (name, change) => { kept[name] = { ...kept[name], ...change }; draw(name); save() }
  const drawAll = () => Object.keys(panels).forEach(draw)
  drawAll()
  addEventListener('resize', drawAll)

  const toggle = name => set(name, { hidden: !hidden(name) })
  addEventListener('keydown', e => {
    if ((e.ctrlKey || e.metaKey) && !e.shiftKey && e.code === 'KeyB' && wide()) { e.preventDefault(); toggle(e.altKey ? 'right' : 'side') }
  })

  document.addEventListener('DOMContentLoaded', () => {
    drawAll()
    for (const b of document.querySelectorAll('[data-panel]')) {
      b.addEventListener('click', () => {
        const name = b.dataset.panel, tab = document.getElementById('panel')?.dataset.tab
        // Another tab's button switches to it; the open one's hides the panel.
        if (!hidden(name) && b.dataset.tab && b.dataset.tab !== tab) return
        toggle(name)
      })
    }
    for (const sash of document.querySelectorAll('[data-sash]')) {
      const name = sash.dataset.sash, p = panels[name]
      const width = x => name === 'side' ? x - 6 : innerWidth - 6 - x
      sash.addEventListener('pointerdown', e => {
        if (e.button) return
        e.preventDefault() // or the drag selects text
        sash.focus({ preventScroll: true })
        sash.setPointerCapture(e.pointerId)
        const from = e.clientX
        let moved = false
        const move = e => {
          if (!moved && Math.abs(e.clientX - from) < 3) return
          moved = true
          root.classList.add('sizing')
          const w = width(e.clientX)
          set(name, w < p.min / 2 ? { hidden: true } : { hidden: false, width: w })
        }
        const end = () => {
          root.classList.remove('sizing')
          sash.removeEventListener('pointermove', move)
          sash.removeEventListener('lostpointercapture', end)
        }
        sash.addEventListener('pointermove', move)
        sash.addEventListener('lostpointercapture', end)
      })
      sash.addEventListener('dblclick', () => set(name, { hidden: false, width: undefined }))
      sash.addEventListener('keydown', e => {
        const step = { ArrowLeft: -20, ArrowRight: 20 }[e.key]
        if (e.key === 'Enter') toggle(name)
        if (!step) return
        e.preventDefault()
        const now = parseInt(root.style.getPropertyValue('--' + name))
        set(name, { hidden: false, width: Math.max(p.min, Math.min(p.max(), now + (name === 'side' ? step : -step))) })
      })
    }
    // Folded groups in the list stay folded.
    for (const d of document.querySelectorAll('details[data-keep]')) if (d.id in (kept.groups || {})) d.open = kept.groups[d.id]
    document.addEventListener('toggle', e => {
      if (e.target.matches('details[data-keep]')) { kept.groups = { ...kept.groups, [e.target.id]: e.target.open }; save() }
    }, true)
  })
})()
