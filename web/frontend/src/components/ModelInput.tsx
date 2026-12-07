import type { EngineModel } from '../lib/provider';

/**
 * Free-text model id with the engine's known models as suggestions. A datalist
 * rather than a select: the CLIs accept ids newer than any list we ship.
 */
export function ModelInput({
  id,
  value,
  onChange,
  models,
  placeholder = 'Engine default',
}: {
  id: string;
  value: string;
  onChange: (value: string) => void;
  models: EngineModel[];
  placeholder?: string;
}) {
  return (
    <>
      <input
        id={id}
        list={`${id}-options`}
        value={value}
        onChange={e => onChange(e.target.value)}
        placeholder={placeholder}
        className="block w-full rounded-lg border border-border-1 bg-surface-0 text-text-1 px-3 py-2 text-sm placeholder:text-text-3 focus:border-accent-primary focus:ring-1 focus:ring-accent-primary outline-none"
      />
      <datalist id={`${id}-options`}>
        {models.map(m => (
          <option key={m.id} value={m.id}>
            {m.name}
          </option>
        ))}
      </datalist>
    </>
  );
}
