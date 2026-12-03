import { Controller } from "@hotwired/stimulus"

// The profile picture field of the settings page. This stub is all that every
// page downloads; the rest (../settings/avatar_crop.js) is a separate chunk
// fetched where the controller appears.
export default class extends Controller {
  static values = { upload: String, image: String, source: String }

  static targets = [
    "current", "file", "cropper", "stage", "image", "zoom",
    "source", "left", "top", "size", "help",
  ]

  async connect() {
    this.gone = false

    const { AvatarCrop } = await import("../settings/avatar_crop.js")

    if (this.gone) return

    this.impl = new AvatarCrop(this)
  }

  disconnect() {
    this.gone = true
    this.impl = null
  }

  choose() { this.fileTarget.click() }
  pick(event) { this.impl?.pick(event) }
  zoom() { this.impl?.zoom() }
  grab(event) { this.impl?.grab(event) }
  drag(event) { this.impl?.drag(event) }
  drop() { this.impl?.drop() }
  nudge(event) { this.impl?.nudge(event) }
  cancel() { this.impl?.cancel() }
}
