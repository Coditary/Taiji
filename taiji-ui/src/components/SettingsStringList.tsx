interface SettingsStringListProps {
  label: string;
  available: string[];
  selected: string[];
  onChange: (next: string[]) => void;
  hint?: string;
}

export function SettingsStringList({ label, available, selected, onChange, hint }: SettingsStringListProps) {
  const set = new Set(selected);
  const toggle = (name: string) => {
    const next = new Set(selected);
    if (next.has(name)) {
      next.delete(name);
    } else {
      next.add(name);
    }
    onChange([...next].sort());
  };

  if (available.length === 0) {
    return (
      <div className="settings-field">
        <span>{label}</span>
        <p className="settings-hint">{hint ?? 'None configured'}</p>
      </div>
    );
  }

  return (
    <fieldset className="settings-field settings-checklist">
      <legend>{label}</legend>
      {hint && <p className="settings-hint">{hint}</p>}
      <ul>
        {available.map((name) => (
          <li key={name}>
            <label className="settings-toggle">
              <input type="checkbox" checked={set.has(name)} onChange={() => toggle(name)} />
              {name}
            </label>
          </li>
        ))}
      </ul>
    </fieldset>
  );
}