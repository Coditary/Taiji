interface AgentTranscriptModalProps {
  agentId: string;
  transcript: string;
  loading: boolean;
  onClose: () => void;
}

export function AgentTranscriptModal({
  agentId,
  transcript,
  loading,
  onClose,
}: AgentTranscriptModalProps) {
  return (
    <div className="modal-backdrop" role="presentation" onClick={onClose}>
      <div
        className="transcript-modal"
        data-testid="agent.transcript-modal"
        role="dialog"
        aria-labelledby="transcript-title"
        onClick={(e) => e.stopPropagation()}
      >
        <header className="transcript-modal-header">
          <h2 id="transcript-title">Agent: {agentId}</h2>
          <button type="button" className="modal-close" onClick={onClose} aria-label="Close">
            ✕
          </button>
        </header>
        <pre className="transcript-modal-body">
          {loading ? 'Loading…' : transcript || '(empty transcript)'}
        </pre>
        <footer className="transcript-modal-footer">Esc: close</footer>
      </div>
    </div>
  );
}