import { SignInStart, SignInPoll, SignOut, AccountStatus } from '../../wailsjs/go/main/App'
import { BrowserOpenURL } from '../../wailsjs/runtime/runtime'

export type Status = { signedIn: boolean; tracksToday: number; tracksPerDay: number; usageKnown: boolean; resetsAt: string }

export const startSignIn = () => SignInStart()
export const pollSignIn = (code: string) => SignInPoll(code)
export const signOut = () => SignOut()
export const accountStatus = (): Promise<Status> => AccountStatus()
export const openSignInPage = (url: string) => BrowserOpenURL(url)

export function usageText(s: Status): string {
  if (!s.usageKnown) return 'usage unavailable'
  return `${s.tracksToday.toLocaleString('en-US')} / ${s.tracksPerDay.toLocaleString('en-US')} today`
}

export function resetText(iso: string): string {
  const d = new Date(iso)
  return isNaN(+d) ? '' : `Resets at ${d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}`
}

import { Library, PickLibrary, SetLibrary, DownloadLink, CancelDownload } from '../../wailsjs/go/main/App'
import { EventsOn } from '../../wailsjs/runtime/runtime'

export const getLibrary = () => Library()
export const pickLibrary = async () => { const d = await PickLibrary(); if (d) await SetLibrary(d); return d }
export const downloadLink = (raw: string) => DownloadLink(raw)
export const cancelDownload = () => CancelDownload()
export const onDownload = (name: 'progress' | 'done' | 'error', fn: (d: any) => void) => EventsOn('download:' + name, fn)
