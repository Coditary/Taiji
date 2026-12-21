import type { ReactNode } from 'react';

interface AssistantMessageFrameProps {
  title: string;
  children: ReactNode;
  footer?: ReactNode;
  streaming?: boolean;
}

export function AssistantMessageFrame({
  title,
  children,
  footer,
  streaming,
}: AssistantMessageFrameProps) {
  return (
    <div className={`tui-msg is-assistant ${streaming ? 'is-streaming' : ''}`}>
      {title ? <div className="tui-msg-label">◈ {title}</div> : null}
      <div className="tui-msg-box">
        {children}
        {streaming ? <span className="stream-block-cursor" aria-hidden /> : null}
      </div>
      {footer ? <div className="tui-msg-footer">{footer}</div> : null}
    </div>
  );
}