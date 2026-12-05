import { Controller } from "@hotwired/stimulus"

export default class extends Controller {
  connect() {
    this.target = document.querySelector(this.targetValue)

    this.element.addEventListener("change", () => {
      if (this.element.value != "") {
        this.element.form.submit()
      }
    }, false)
  }
}
