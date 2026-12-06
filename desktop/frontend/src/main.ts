import './styles/motion.css'
import './lib/light/light.css'
import './styles/ui.css'       // last: the interface tokens and base
import { initMotion } from './lib/motion'
import { initTheme } from './lib/theme'
import { applyUserTheme } from './lib/usertheme'
import { mount } from 'svelte'
import App from './App.svelte'

initTheme()
applyUserTheme()
void initMotion()

export default mount(App, { target: document.getElementById('app')! })
