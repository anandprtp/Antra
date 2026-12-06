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

import { Library, PickLibrary, SetLibrary, CancelDownload, Settings, SetSettings, FFmpegFound } from '../../wailsjs/go/main/App'
import { EventsOn } from '../../wailsjs/runtime/runtime'

export const getLibrary = () => Library()
export const pickLibrary = async () => { const d = await PickLibrary(); if (d) await SetLibrary(d); return d }
export const cancelDownload = () => CancelDownload()

// keys match Settings' JSON tags in Go
export type Prefs = { library: string; format: string; prefer_explicit: boolean; strict_matching: boolean; allow_16bit_fallback: boolean }
export const getSettings = (): Promise<Prefs> => Settings()
export const saveSettings = (p: Prefs) => SetSettings(p as any)
export const ffmpegFound = (): Promise<boolean> => FFmpegFound()
export const FORMATS: [string, string][] = [
  ['flac', 'FLAC (best available)'], ['flac24', 'FLAC 24-bit'], ['flac16', 'FLAC 16-bit'],
  ['alac', 'ALAC'], ['aac', 'AAC'], ['opus', 'Opus'], ['mp3', 'MP3'],
]

import { PreviewLinks, PickPlaylistFile, DownloadSelection, CancelPreview } from '../../wailsjs/go/main/App'

export type TrackView = { RowID: string; Title: string; Artist: string; Album: string; DurationMs: number; Explicit: boolean | null; PreviewURL: string; HasISRC: boolean; Guessed: boolean }
export type ReleaseView = { ID: string; Service: string; Kind: string; Title: string; Artist: string; ArtURL: string; Date: string; Truncated: boolean; Note: string; Tracks: TrackView[] }
export type PreviewResult = { Releases: ReleaseView[] | null; Junk: string[] | null; Errors: { Link: string; Message: string }[] | null; Cancelled: boolean }
export type RowEvent = { RowID: string; State: string; Kind: string; Result: { Path: string; Source: string; Format: string; Skipped: boolean; DailyLimit: boolean; Reasons: string[] | null } | null; Err: string; Done: number; Total: number; Notes: string[] | null }
export type Summary = { Done: number; Skipped: number; Failed: number; DailyLimit: number; Cancelled: boolean; SignedOut: boolean; Reset: string | null; Notes: string[] | null; Orphans: string[] | null; Pruned: string[] | null }

export const previewLinks = (text: string): Promise<PreviewResult> => PreviewLinks(text) as any
export const pickPlaylistFile = (): Promise<PreviewResult> => PickPlaylistFile() as any
export const cancelPreview = () => CancelPreview()
export const onPreviewProgress = (fn: (p: { Done: number; Total: number }) => void) => EventsOn('preview:progress', fn)
export const downloadSelection = (releaseId: string, rowIds: string[]) => DownloadSelection(releaseId, rowIds)
export const onRow = (fn: (e: RowEvent) => void) => EventsOn('download:row', fn)
export const onSummary = (fn: (s: Summary) => void) => EventsOn('download:summary', fn)

export function clock(ms: number): string {
  const s = Math.round(ms / 1000), h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), r = String(s % 60).padStart(2, '0')
  return h ? `${h}:${String(m).padStart(2, '0')}:${r}` : `${m}:${r}`
}
