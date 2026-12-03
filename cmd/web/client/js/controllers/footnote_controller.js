import { Controller } from "@hotwired/stimulus"

// Shows a footnote in a popover when its number is clicked. It sits on <body>, because references are in
// every rendered post on a page. The markdown renderer links each reference (a.footnote-ref) to its note
// in the list under the post, so without this controller the number jumps to the note.
//
// One popover serves the page. On a wide screen it opens under the number; on a narrow one it is a sheet
// at the bottom of the screen. Esc, a click outside it, its close button or the same number close it.
const sheetQuery = "(max-width: 599px)"

export default class extends Controller {
  connect() {
    this.onClick = this.click.bind(this)
    this.onPointerDown = this.pointerDown.bind(this)
    // a phone resizes the window as its address bar hides, so the open note follows instead of closing
    this.onResize = () => {
      if (this.current && this.popover?.matches(":popover-open")) {
        this.layout(this.popover, this.current)
      }
    }
    this.element.addEventListener("pointerdown", this.onPointerDown)
    this.element.addEventListener("click", this.onClick)
    window.addEventListener("resize", this.onResize)
  }

  disconnect() {
    this.element.removeEventListener("pointerdown", this.onPointerDown)
    this.element.removeEventListener("click", this.onClick)
    window.removeEventListener("resize", this.onResize)
    this.popover?.remove()
  }

  // A press outside the popover closes it (light dismiss) before the click arrives, so whether the
  // pressed number was the open one is noted here: the toggle event that forgets it comes later.
  pointerDown(e) {
    const ref = e.target.closest?.("a.footnote-ref")
    this.pressedOpen = ref && ref === this.current ? ref : null
  }

  click(e) {
    const ref = e.target.closest("a.footnote-ref")
    if (!ref || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) {
      return
    }

    const note = document.getElementById(decodeURIComponent(ref.hash.slice(1)))
    if (!note || typeof HTMLElement.prototype.showPopover !== "function") {
      return
    }

    e.preventDefault()

    const wasOpen = this.current === ref || this.pressedOpen === ref
    this.pressedOpen = null
    if (wasOpen) {
      this.hide()
      return
    }

    this.show(ref, note)
  }

  show(ref, note) {
    const pop = this.ensurePopover()
    this.hide()

    const body = pop.querySelector(".fn-pop__body")
    body.replaceChildren(...[...note.childNodes].map((n) => n.cloneNode(true)))
    for (const back of body.querySelectorAll(".footnote-backref")) {
      // the no-break space before the back link goes with it
      const prev = back.previousSibling
      if (prev?.nodeType === Node.TEXT_NODE) {
        prev.textContent = prev.textContent.replace(/ $/, "")
      }
      back.remove()
    }

    pop.querySelector(".fn-pop__num").textContent = `Note ${ref.textContent.trim()}`

    this.current = ref
    ref.setAttribute("aria-expanded", "true")
    ref.setAttribute("aria-controls", pop.id)

    pop.showPopover()
    this.layout(pop, ref)
  }

  layout(pop, ref) {
    const sheet = window.matchMedia(sheetQuery).matches
    pop.classList.toggle("fn-pop--sheet", sheet)

    if (sheet) {
      pop.style.left = ""
      pop.style.top = ""
    } else {
      this.place(pop, ref)
    }
  }

  hide() {
    if (this.popover?.matches(":popover-open")) {
      this.popover.hidePopover()
    }
  }

  // Under the number, kept inside the window; the arrow points at the number.
  place(pop, ref) {
    const gap = 8
    const r = ref.getBoundingClientRect()
    const width = pop.offsetWidth
    const center = r.left + r.width / 2
    const left = Math.min(Math.max(gap, center - 24), document.documentElement.clientWidth - width - gap)

    pop.style.left = `${left + window.scrollX}px`
    pop.style.top = `${r.bottom + window.scrollY + gap + 2}px`
    pop.style.setProperty("--fn-pop-arrow", `${Math.max(12, center - left - 6)}px`)
  }

  // A boosted navigation replaces the body's content, the popover with it, so it is made again when gone.
  ensurePopover() {
    if (this.popover?.isConnected) {
      return this.popover
    }

    const pop = document.createElement("div")
    pop.id = "footnote-popover"
    pop.className = "fn-pop"
    pop.popover = "auto"
    pop.setAttribute("role", "note")

    const head = document.createElement("div")
    head.className = "fn-pop__head"
    const num = document.createElement("span")
    num.className = "fn-pop__num"
    const close = document.createElement("button")
    close.type = "button"
    close.className = "fn-pop__close"
    close.setAttribute("aria-label", "Close")
    close.textContent = "×"
    close.addEventListener("click", () => this.hide())
    head.append(num, close)

    const body = document.createElement("div")
    body.className = "fn-pop__body"
    pop.append(head, body)

    pop.addEventListener("toggle", (e) => {
      if (e.newState === "closed" && this.current) {
        this.current.setAttribute("aria-expanded", "false")
        this.current = null
      }
    })

    document.body.append(pop)
    this.popover = pop

    return pop
  }
}
