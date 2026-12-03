import htmx from 'htmx.org';

// How far an arrow key moves the picture, in pixels of the stage.
const NUDGE = 4

// AvatarCrop uploads an image, shows it under the round mask and writes the
// square inside the mask into the form's hidden fields, as fractions of the
// image: left and size of its width, top of its height (media.Crop).
export class AvatarCrop {
  constructor(ctl) {
    this.ctl = ctl
    this.x = 0
    this.y = 0
    this.w = 0
    this.h = 0
    this.grabbed = null

    // a refused save comes back with its upload, so the cropper opens on it
    if (ctl.sourceValue) {
      this.open(ctl.sourceValue)
    }
  }

  async pick(event) {
    const file = event.target.files[0]
    event.target.value = ""

    if (!file) return

    const ctl = this.ctl
    const help = ctl.helpTarget.textContent
    ctl.helpTarget.textContent = "Uploading…"

    try {
      const fname = await upload(ctl.uploadValue, file)
      this.open(fname)
    } catch (e) {
      htmx.trigger("body", "operation:error", e)
    } finally {
      ctl.helpTarget.textContent = help
    }
  }

  open(fname) {
    const ctl = this.ctl
    const img = this.image()

    img.onload = () => {
      this.w = img.naturalWidth
      this.h = img.naturalHeight
      ctl.sourceTarget.value = fname
      ctl.zoomTarget.value = 1
      ctl.currentTarget.hidden = true
      ctl.cropperTarget.hidden = false

      const s = this.stage()
      const d = this.shown()
      this.x = (s - d.w) / 2
      this.y = (s - d.h) / 2
      this.draw()
      ctl.stageTarget.focus()
    }

    img.src = ctl.imageValue.replace("FNAME", fname)
  }

  cancel() {
    const ctl = this.ctl
    ctl.cropperTarget.hidden = true
    ctl.currentTarget.hidden = false
    ctl.sourceTarget.value = ""
  }

  // zooming keeps the point under the middle of the circle where it is
  zoom() {
    const s = this.stage()
    const before = this.shown()
    const cx = (s / 2 - this.x) / before.w
    const cy = (s / 2 - this.y) / before.h
    const after = this.shown()

    this.x = s / 2 - cx * after.w
    this.y = s / 2 - cy * after.h
    this.draw()
  }

  grab(event) {
    this.grabbed = { px: event.clientX, py: event.clientY, x: this.x, y: this.y }
    this.ctl.stageTarget.setPointerCapture(event.pointerId)
  }

  drag(event) {
    if (!this.grabbed) return

    this.x = this.grabbed.x + event.clientX - this.grabbed.px
    this.y = this.grabbed.y + event.clientY - this.grabbed.py
    this.draw()
  }

  drop() {
    this.grabbed = null
  }

  nudge(event) {
    const moves = { ArrowLeft: [NUDGE, 0], ArrowRight: [-NUDGE, 0], ArrowUp: [0, NUDGE], ArrowDown: [0, -NUDGE] }
    const move = moves[event.key]

    if (!move) return

    event.preventDefault()
    this.x += move[0]
    this.y += move[1]
    this.draw()
  }

  // the picture on the stage, made when the first one is opened: an img
  // without a source would be an image that never loads
  image() {
    let img = this.ctl.stageTarget.querySelector("img")

    if (!img) {
      img = document.createElement("img")
      img.alt = ""
      img.draggable = false
      this.ctl.stageTarget.prepend(img)
    }

    return img
  }

  stage() {
    return this.ctl.stageTarget.clientWidth
  }

  // the image's size on the stage: at zoom 1 its short side fills the circle
  shown() {
    const scale = this.stage() / Math.min(this.w, this.h) * parseFloat(this.ctl.zoomTarget.value)
    return { w: this.w * scale, h: this.h * scale }
  }

  draw() {
    const ctl = this.ctl
    const s = this.stage()
    const d = this.shown()

    // the image always covers the circle
    this.x = Math.min(0, Math.max(s - d.w, this.x))
    this.y = Math.min(0, Math.max(s - d.h, this.y))

    const img = this.image()
    img.style.width = `${d.w}px`
    img.style.height = `${d.h}px`
    img.style.transform = `translate(${this.x}px, ${this.y}px)`

    ctl.leftTarget.value = (-this.x / d.w).toFixed(5)
    ctl.topTarget.value = (-this.y / d.h).toFixed(5)
    ctl.sizeTarget.value = (s / d.w).toFixed(5)
  }
}

// upload posts the file to the media upload action and returns the stored
// file's name.
async function upload(url, file) {
  let headers = {}

  try {
    headers = JSON.parse(document.body.getAttribute("hx-headers") || "{}")
  } catch (e) {
    console.warn("failed to parse additional headers", e)
  }

  const body = new FormData()
  body.append("file", file)

  const response = await fetch(url, { method: "POST", headers, body })
  const json = await response.json()

  if (!response.ok) {
    throw json
  }

  return json.uploaded_url
}
