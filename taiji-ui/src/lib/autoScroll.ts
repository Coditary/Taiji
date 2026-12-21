export const AUTO_SCROLL_BOTTOM_THRESHOLD_PX = 80;

export function isNearBottom(
  scrollTop: number,
  clientHeight: number,
  scrollHeight: number,
  thresholdPx: number = AUTO_SCROLL_BOTTOM_THRESHOLD_PX,
): boolean {
  const distanceFromBottom = scrollHeight - (scrollTop + clientHeight);
  return distanceFromBottom <= thresholdPx;
}

export function shouldAutoScroll(params: {
  stickToBottom: boolean;
  isNewTurnOrRun: boolean;
}): boolean {
  return params.isNewTurnOrRun || params.stickToBottom;
}
