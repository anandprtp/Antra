// The only door to Go: Wails bindings and the runtime calls the UI uses are re-exported here; nothing else imports wailsjs.
export * from '../../../wailsjs/go/main/App.js';
export { BrowserOpenURL, ClipboardGetText, EventsOn, WindowMinimise, WindowToggleMaximise, WindowIsMaximised, Quit, Environment, OnFileDrop } from '../../../wailsjs/runtime/runtime.js';
