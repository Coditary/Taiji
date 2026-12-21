import type { ReactNode } from 'react';
import { useAppearance } from '../lib/appearanceContext';
import { AssistantMessageFrame } from './AssistantMessageFrame';

interface AssistantMessageProps {
  title: string;
  children: ReactNode;
  footer?: ReactNode;
  streaming?: boolean;
}

export function AssistantMessage({ title, children, footer, streaming }: AssistantMessageProps) {
  const style = useAppearance().assistant_message_style;

  if (style === 'plain') {
    return (
      <div className={`asst-plain ${streaming ? 'is-streaming' : ''}`}>
        {children}
        {footer}
      </div>
    );
  }
  if (style === 'messenger' || style === 'card') {
    return (
      <div className={`asst-bubble ${streaming ? 'is-streaming' : ''}`}>
        {title ? <div className="asst-bubble-label">{title}</div> : null}
        {children}
        {footer}
      </div>
    );
  }
  if (style === 'terminal') {
    return (
      <div className={`asst-terminal ${streaming ? 'is-streaming' : ''}`}>
        <div className="asst-terminal-prompt" aria-hidden>
          $
        </div>
        <div className="asst-terminal-body">
          {children}
          {footer}
        </div>
      </div>
    );
  }
  if (style === 'log') {
    return (
      <div className={`asst-log ${streaming ? 'is-streaming' : ''}`}>
        <span className="asst-log-tag">[assistant]</span> {children}
        {footer}
      </div>
    );
  }
  if (style === 'section') {
    return (
      <div className={`asst-section ${streaming ? 'is-streaming' : ''}`}>
        {title ? (
          <div className="asst-section-rule" aria-hidden>
            ─── {title} ───
          </div>
        ) : null}
        {children}
        {footer}
      </div>
    );
  }
  if (style === 'block') {
    return (
      <AssistantMessageFrame title={title} footer={footer} streaming={streaming}>
        {children}
      </AssistantMessageFrame>
    );
  }

  return (
    <AssistantMessageFrame title={title} footer={footer} streaming={streaming}>
      {children}
    </AssistantMessageFrame>
  );
}