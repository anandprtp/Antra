// C7-R14: a result or card that is a release hands its link to the Download screen's preview.
import { pendingLink } from './palette';
import { go } from './route';

export function openLink(url: string): void {
  pendingLink.set(url);
  go('download');
}
