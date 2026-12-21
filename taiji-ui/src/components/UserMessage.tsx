import { formatMessageTime } from '../lib/appearance';
import { useAppearance } from '../lib/appearanceContext';

interface UserMessageProps {
  text: string;
  sentAt?: string;
}

export function UserMessage({ text, sentAt }: UserMessageProps) {
  const prefs = useAppearance();
  const style = prefs.user_message_style;
  const clock = prefs.message_time_clock === '12h' ? '12h' : '24h';
  const time = sentAt ? formatMessageTime(sentAt, clock) : '';

  if (style === 'plain' || style === 'log') {
    return <div className="msg-user-plain">{text}</div>;
  }
  if (style === 'terminal') {
    return (
      <div className="msg-user-terminal">
        <span className="msg-user-prompt" aria-hidden>
          ❯{' '}
        </span>
        {text}
      </div>
    );
  }

  return (
    <div className="tui-msg is-user">
      <div className="tui-msg-label">👤 You</div>
      <div className="tui-msg-box">
        <div className="tui-msg-body">{text}</div>
        <time className="tui-msg-time">{time}</time>
      </div>
    </div>
  );
}