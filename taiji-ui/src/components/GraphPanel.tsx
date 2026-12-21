import { useState } from 'react';
import type { GraphView } from '../types/protocol';

export function GraphPanel({ graph, forceOpen }: { graph?: GraphView | null; forceOpen?: boolean }) {
  const [compact, setCompact] = useState(true);
  if (!graph?.active) return null;
  const expanded = forceOpen || !compact;
  const title = graph.current_title || graph.graph_name || graph.graph_id || 'Graph';

  return (
    <section className="graph-panel" data-testid="graph.panel">
      <button type="button" className="graph-panel-head" onClick={() => setCompact((v) => !v)}>
        <span>{expanded ? '▾' : '▸'} {title}</span>
        {graph.breadcrumb ? <span className="graph-panel-crumb">{graph.breadcrumb}</span> : null}
      </button>
      {expanded ? (
        <div className="graph-panel-body">
          {(graph.tree_lines ?? []).map((line, i) => (
            <div key={i} className="graph-panel-line">{line}</div>
          ))}
          {(graph.successors ?? []).length > 0 ? (
            <div className="graph-panel-next">
              {(graph.successors ?? []).map((node, i) => (
                <div key={node.id} className="graph-panel-line">
                  {i + 1}. {node.title || node.label || node.id}
                </div>
              ))}
            </div>
          ) : null}
          {graph.exit_hint ? <div className="graph-panel-hint">{graph.exit_hint}</div> : null}
        </div>
      ) : null}
    </section>
  );
}
