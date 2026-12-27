// The filters remove most YouTube ads before they load. This is the safety net
// for the ones that still start: press "skip", or jump to the end.
let muted = false;
setInterval(async () => {
  const player = document.querySelector('.html5-video-player');
  const video = player?.querySelector('video');
  if (!video) return;
  if (!player.classList.contains('ad-showing')) {
    if (muted) {
      video.muted = false;
      muted = false;
    }
    return;
  }
  const { on = true, off = [] } = await chrome.storage.local.get(['on', 'off']);
  if (!on || off.includes('youtube.com')) return;
  if (!video.muted) {
    video.muted = true;
    muted = true;
  }
  player.querySelector('.ytp-skip-ad-button, .ytp-ad-skip-button-modern, .ytp-ad-skip-button')?.click();
  if (Number.isFinite(video.duration) && video.duration > 0 && video.currentTime < video.duration - 0.3) {
    video.currentTime = video.duration - 0.1;
  }
}, 400);
