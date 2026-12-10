import { useState, useTransition } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button, ErrorBanner, Modal } from '../../components/ui';
import { api } from '../../lib/api';
import {
  GRANT_LEVELS,
  createAccessRules,
  deleteAccessRules,
  listUserGroups,
  updateAccessRule,
  useInvalidateAccess,
  type AccessRule,
  type GrantLevel,
} from './api';

export type ProjectOption = { id: string; name: string };

/** Projects offered when adding rules. */
export function useProjectOptions() {
  return useQuery({
    queryKey: ['access-project-options'],
    queryFn: async () => {
      const data = await api<{ projects?: ProjectOption[] }>('projects.get_all_ex', {
        page: 0,
        page_size: 500,
        order_by: ['name'],
        only_fields: ['name'],
        search_hidden: true,
      });
      return data.projects ?? [];
    },
  });
}

/** A permission row: one project and level with the groups holding it. */
export type RuleRow = { project: string; level: GrantLevel; rules: AccessRule[] };

/** Groups rules by project and level, as the Access Rules table lists them. */
export function groupRules(rules: AccessRule[]): RuleRow[] {
  const keys = [...new Set(rules.map((rule) => `${rule.project}\u0000${rule.level}`))];
  return keys.map((key) => {
    const members = rules.filter((rule) => `${rule.project}\u0000${rule.level}` === key);
    return { project: members[0].project, level: members[0].level, rules: members };
  });
}

/** Adds rules, or edits the level and groups of an existing row. */
export function RuleDialog({
  row,
  fixedProject,
  onClose,
}: {
  row?: RuleRow;
  /** Set when the dialog opens from a project, so the project cannot be changed. */
  fixedProject?: ProjectOption;
  onClose: () => void;
}) {
  const invalidate = useInvalidateAccess();
  const projects = useProjectOptions();
  const groups = useQuery({ queryKey: ['access-user-groups'], queryFn: listUserGroups });
  const [project, setProject] = useState(row?.project ?? fixedProject?.id ?? '');
  const [level, setLevel] = useState<GrantLevel>(row?.level ?? 'view');
  const [selected, setSelected] = useState<string[]>(row?.rules.map((rule) => rule.group) ?? []);
  const [custom, setCustom] = useState('');
  const [error, setError] = useState<unknown>(null);
  const [saving, startSaving] = useTransition();
  const editing = Boolean(row);

  const known = [...new Set([...(groups.data ?? []).map((group) => group.name), ...selected])].sort((a, b) => a.localeCompare(b));
  const toggle = (name: string) => setSelected((current) => (current.includes(name) ? current.filter((item) => item !== name) : [...current, name]));
  const addCustom = () => {
    const name = custom.trim();
    if (name && !selected.some((item) => item.toLowerCase() === name.toLowerCase())) setSelected([...selected, name]);
    setCustom('');
  };

  const save = () => startSaving(async () => {
    setError(null);
    try {
      if (row) {
        const keep = new Set(selected.map((name) => name.toLowerCase()));
        const removed = row.rules.filter((rule) => !keep.has(rule.group.toLowerCase())).map((rule) => rule.id);
        const kept = row.rules.filter((rule) => keep.has(rule.group.toLowerCase()));
        const added = selected.filter((name) => !row.rules.some((rule) => rule.group.toLowerCase() === name.toLowerCase()));
        if (removed.length) await deleteAccessRules(removed);
        if (level !== row.level) await Promise.all(kept.map((rule) => updateAccessRule(rule.id, level)));
        if (added.length) await createAccessRules({ project: row.project, groups: added, level });
      } else {
        await createAccessRules({ project, groups: selected, level });
      }
      await invalidate();
      onClose();
    } catch (caught) {
      setError(caught);
    }
  });

  const valid = Boolean(project) && selected.length > 0;
  return (
    <Modal
      title={editing ? 'EDIT RULE' : 'ADD ACCESS RULES'}
      iconClass="al-ico-projects"
      width={560}
      onClose={onClose}
      actions={<><Button variant="outlined" onClick={onClose}>CANCEL</Button><Button variant="primary" disabled={!valid || saving} onClick={() => void save()}>{editing ? 'SAVE' : 'ADD'}</Button></>}
    >
      <ErrorBanner error={error} />
      <label className="field">
        <span>Project</span>
        {editing || fixedProject ? (
          <input className="input" aria-label="Project" disabled value={fixedProject?.name ?? projects.data?.find((item) => item.id === project)?.name ?? project} />
        ) : (
          <select className="input" aria-label="Project" value={project} onChange={(event) => setProject(event.target.value)}>
            <option value="">Select a project</option>
            {(projects.data ?? []).map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
          </select>
        )}
      </label>
      <label className="field">
        <span>Permission</span>
        <select className="input" aria-label="Permission" value={level} onChange={(event) => setLevel(GRANT_LEVELS.find((item) => item.value === event.target.value)?.value ?? 'view')}>
          {GRANT_LEVELS.map((item) => <option key={item.value} value={item.value}>{item.label}</option>)}
        </select>
      </label>
      <div className="field">
        <span>Groups</span>
        <div className="access-groups" role="group" aria-label="Groups">
          {known.length === 0 ? <span className="cell-secondary">{groups.isLoading ? 'Loading…' : 'No groups yet. Type a group name below.'}</span> : null}
          {known.map((name) => (
            <label key={name} className="access-groups__item">
              <input type="checkbox" checked={selected.includes(name)} onChange={() => toggle(name)} />
              <span>{name}</span>
            </label>
          ))}
        </div>
        <div className="row-field">
          <input
            className="input"
            aria-label="Group name"
            placeholder="Add a group by name"
            value={custom}
            onChange={(event) => setCustom(event.target.value)}
            onKeyDown={(event) => { if (event.key === 'Enter') { event.preventDefault(); addCustom(); } }}
          />
          <Button variant="outlined" disabled={!custom.trim()} onClick={addCustom}>Add group</Button>
        </div>
      </div>
    </Modal>
  );
}
