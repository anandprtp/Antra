import './styles/motion.css'
import './lib/light/light.css'
import './styles/ui.css'       // the interface tokens and base
import './styles/themes.css'   // last: the named themes override ui.css by order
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
