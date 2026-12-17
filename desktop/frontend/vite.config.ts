import { defineConfig } from 'vite'
import { svelte } from '@sveltejs/vite-plugin-svelte'

// appType 'mpa': no index.html fallback, so under `wails dev` an unknown path such as /local/a/<id> reaches the Go
// AssetServer handler (Downloaded Music audio and covers) instead of the page; the app routes by hash only.
export default defineConfig({ plugins: [svelte()], appType: 'mpa' })
