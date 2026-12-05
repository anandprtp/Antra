// One preview <audio> for the whole app: starting a preview stops the one playing.
let audio: HTMLAudioElement | null = null
export const player = $state({ url: '' })

export function togglePreview(url: string) {
  if (!url.toLowerCase().startsWith('https://')) return
  if (!audio) {
    audio = new Audio()
    audio.addEventListener('ended', () => { player.url = '' })
    audio.addEventListener('error', () => { player.url = '' })
  }
  if (player.url === url) { audio.pause(); player.url = ''; return }
  audio.src = url
  player.url = url
  audio.play().catch(() => { player.url = '' })
}

export function stopPreview() { audio?.pause(); player.url = '' }
