import './styles/motion.css'
import './lib/light/light.css'
import './styles/ui.css'       // last: the interface tokens and base
import { initMotion } from './lib/motion'
import { initTheme } from './lib/theme'
import { applyUserTheme } from './lib/usertheme'
import { initFont } from './lib/fonts'
import { mount } from 'svelte'
import App from './App.svelte'

initTheme()
applyUserTheme()
initFont()
void initMotion()

export default mount(App, { target: document.getElementById('app')! })
