import { Controller } from "@hotwired/stimulus"

export default class extends Controller {
  static values = { }

  connect() {
    this.target = this.element.querySelector(".block-container-spoiler-summary")
    this.content = this.element.querySelector(".block-container-spoiler-content")

    this.target.addEventListener("click", (e) => {
      e.preventDefault()
      this.show()
    }, false)
  }

  show() {
    this.content.classList.add("show")
    this.target.setAttribute("aria-expanded", "true")
    this.target.hidden = true

    // the renderer hides the notes referenced only from a spoiler until it opens
    for (const ref of this.content.querySelectorAll("a.footnote-ref")) {
      const note = document.getElementById(decodeURIComponent(ref.hash.slice(1)))
      if (note) {
        note.hidden = false
        const list = note.closest(".footnotes")
        if (list) {
          list.hidden = false
        }
      }
    }
  }
}
