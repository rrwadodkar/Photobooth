import { useCallback, useEffect, useMemo, useState } from 'react';
import { useLibrary } from '../state/library';
import {
  addFamilyToGroup,
  createFamilyGroup,
  deleteFamilyGroup,
  fetchFamilyGroupDetail,
  removeFamilyFromGroup,
} from '../lib/api';
import { decoratePhotos } from './Families';
import MomentCard from '../components/MomentCard';
import Modal from '../components/ui/Modal';
import { Avatar } from '../components/ui/Avatar';
import { EmptyState } from '../components/ui/EmptyState';
import { Icon } from '../components/ui/Icon';
import { useToast } from '../components/ui/Toast';

/**
 * FamilyGroups — group multiple Families together and browse photos across all constituent families.
 */
export default function FamilyGroups({
  groupId,
  onOpenGroup,
  onBack,
  onOpenFamily,
  onOpenPhoto,
}) {
  if (groupId) {
    return (
      <FamilyGroupDetail
        groupId={groupId}
        onBack={onBack}
        onOpenFamily={onOpenFamily}
        onOpenPhoto={onOpenPhoto}
      />
    );
  }

  return <FamilyGroupsDirectory onOpenGroup={onOpenGroup} />;
}

function FamilyGroupsDirectory({ onOpenGroup }) {
  const lib = useLibrary();
  const { showToast } = useToast();
  const groups = lib.familyGroups ?? [];
  const families = lib.families ?? [];

  const [createOpen, setCreateOpen] = useState(false);
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [selectedFamilyIds, setSelectedFamilyIds] = useState([]);
  const [familySearch, setFamilySearch] = useState('');
  const [busy, setBusy] = useState(false);

  const filteredFamilies = useMemo(() => {
    const q = familySearch.trim().toLowerCase();
    if (!q) return families;
    return families.filter((f) => (f.name || '').toLowerCase().includes(q));
  }, [families, familySearch]);

  const toggleInitialFamily = (familyId) => {
    setSelectedFamilyIds((prev) =>
      prev.includes(familyId) ? prev.filter((id) => id !== familyId) : [...prev, familyId],
    );
  };

  const resetModal = () => {
    setName('');
    setDescription('');
    setSelectedFamilyIds([]);
    setFamilySearch('');
  };

  const handleCreate = async (e) => {
    e.preventDefault();
    const trimmed = name.trim();
    if (!trimmed || busy) return;
    setBusy(true);
    try {
      const created = await createFamilyGroup({
        name: trimmed,
        description: description.trim(),
        family_ids: selectedFamilyIds,
      });
      await lib.refreshFamilyGroups?.();
      showToast(`Created family group "${created.name}"`, 'success');
      setCreateOpen(false);
      resetModal();
      onOpenGroup?.(created.id);
    } catch (err) {
      showToast(err?.message || 'Failed to create family group', 'error');
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="view">
      <div className="page-head">
        <div>
          <h1>Family groups</h1>
          <p className="sub">
            {groups.length} {groups.length === 1 ? 'family group' : 'family groups'} · combine multiple families to see all photos together
          </p>
        </div>
        <div className="page-head__actions">
          <button
            id="create-family-group-btn"
            type="button"
            className="btn btn--red"
            onClick={() => setCreateOpen(true)}
          >
            <Icon name="plus" size={16} />
            New family group
          </button>
        </div>
      </div>

      {groups.length === 0 ? (
        <EmptyState
          icon="users"
          title="No family groups yet"
          description="Combine multiple families into a group to collect every photo of their members in one place."
          action={
            <button type="button" className="btn btn--red btn--sm" onClick={() => setCreateOpen(true)}>
              Create family group
            </button>
          }
        />
      ) : (
        <div className="families-grid">
          {groups.map((group) => {
            const memberFamilies = group.families || [];
            const uniquePeople = [];
            const seenPeople = new Set();
            for (const fam of memberFamilies) {
              for (const m of fam.members || []) {
                if (!seenPeople.has(m.id)) {
                  seenPeople.add(m.id);
                  uniquePeople.push(m);
                }
              }
            }
            return (
              <button
                key={group.id}
                type="button"
                className="family-card"
                onClick={() => onOpenGroup?.(group.id)}
              >
                <div className="family-card__avatars">
                  {uniquePeople.length > 0 ? (
                    uniquePeople.slice(0, 5).map((member) => (
                      <Avatar
                        key={member.id}
                        src={lib.avatarForPerson?.(member.id)}
                        name={member.name}
                        size={42}
                      />
                    ))
                  ) : (
                    <span className="family-card__empty-badge">
                      <Icon name="users" size={18} />
                    </span>
                  )}
                  {uniquePeople.length > 5 ? (
                    <span className="family-card__more">+{uniquePeople.length - 5}</span>
                  ) : null}
                </div>
                <div className="family-card__body">
                  <h3>{group.name}</h3>
                  {group.description ? (
                    <p className="family-card__desc">{group.description}</p>
                  ) : null}
                  <div className="family-card__meta">
                    <span>
                      {memberFamilies.length} {memberFamilies.length === 1 ? 'family' : 'families'}
                    </span>
                    <span aria-hidden="true">→</span>
                  </div>
                </div>
              </button>
            );
          })}
        </div>
      )}

      <Modal
        open={createOpen}
        onClose={() => {
          setCreateOpen(false);
          resetModal();
        }}
        title="New family group"
        description="Name a group and optionally select multiple families to include."
        footer={
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10 }}>
            <button
              type="button"
              className="btn btn--ghost"
              onClick={() => {
                setCreateOpen(false);
                resetModal();
              }}
            >
              Cancel
            </button>
            <button
              id="submit-create-family-group"
              type="submit"
              form="create-family-group-form"
              className="btn btn--red"
              disabled={busy || !name.trim()}
            >
              {busy ? 'Creating…' : 'Create group'}
            </button>
          </div>
        }
      >
        <form id="create-family-group-form" onSubmit={handleCreate} style={{ display: 'grid', gap: 14 }}>
          <div className="field">
            <label className="field__label" htmlFor="family-group-name-input">
              Group name
            </label>
            <input
              id="family-group-name-input"
              type="text"
              className="input"
              placeholder="e.g. Extended Family Reunion"
              value={name}
              onChange={(e) => setName(e.target.value)}
              autoFocus
            />
          </div>

          <div className="field">
            <label className="field__label" htmlFor="family-group-description-input">
              Description (optional)
            </label>
            <input
              id="family-group-description-input"
              type="text"
              className="input"
              placeholder="Parents, cousins, in-laws, etc."
              value={description}
              onChange={(e) => setDescription(e.target.value)}
            />
          </div>

          {families.length > 0 ? (
            <div className="field">
              <label className="field__label" htmlFor="create-group-family-search">
                Add families ({selectedFamilyIds.length} selected)
              </label>
              {families.length > 6 ? (
                <input
                  id="create-group-family-search"
                  type="search"
                  className="input"
                  placeholder="Search families by name…"
                  value={familySearch}
                  onChange={(e) => setFamilySearch(e.target.value)}
                  style={{ marginBottom: 8 }}
                />
              ) : null}
              <div className="family-people-picker">
                {filteredFamilies.map((fam) => {
                  const checked = selectedFamilyIds.includes(fam.id);
                  const memberCount = (fam.members || []).length;
                  return (
                    <button
                      key={fam.id}
                      type="button"
                      className={`family-person-pick${checked ? ' is-selected' : ''}`}
                      onClick={() => toggleInitialFamily(fam.id)}
                      aria-pressed={checked}
                    >
                      <Icon name="users" size={16} />
                      <span>{fam.name}</span>
                      <span className="family-person-pick__plus">{memberCount}</span>
                    </button>
                  );
                })}
              </div>
            </div>
          ) : null}
        </form>
      </Modal>
    </div>
  );
}

export function FamilyGroupDetail({ groupId, onBack, onOpenFamily, onOpenPhoto }) {
  const lib = useLibrary();
  const { showToast } = useToast();
  const allFamilies = lib.families ?? [];

  const [group, setGroup] = useState(null);
  const [photos, setPhotos] = useState([]);
  const [loading, setLoading] = useState(true);
  const [busyFamilyId, setBusyFamilyId] = useState('');
  const [deleting, setDeleting] = useState(false);
  const [familySearch, setFamilySearch] = useState('');

  const loadDetail = useCallback(async () => {
    if (!groupId) return;
    setLoading(true);
    try {
      const detail = await fetchFamilyGroupDetail(groupId);
      setGroup(detail.group || null);
      setPhotos(decoratePhotos(detail.photos || []));
    } catch (err) {
      showToast(err?.message || 'Failed to load family group', 'error');
    } finally {
      setLoading(false);
    }
  }, [groupId, showToast]);

  useEffect(() => {
    loadDetail();
  }, [loadDetail]);

  const groupFamilies = group?.families || [];
  const memberFamilyIdSet = useMemo(() => new Set(groupFamilies.map((f) => f.id)), [groupFamilies]);

  const availableFamilies = useMemo(() => {
    const q = familySearch.trim().toLowerCase();
    return allFamilies
      .filter((f) => !memberFamilyIdSet.has(f.id))
      .filter((f) => !q || (f.name || '').toLowerCase().includes(q));
  }, [allFamilies, memberFamilyIdSet, familySearch]);

  const handleAddFamily = async (familyId) => {
    if (!groupId || !familyId || busyFamilyId) return;
    setBusyFamilyId(familyId);
    try {
      await addFamilyToGroup(groupId, familyId);
      await Promise.all([loadDetail(), lib.refreshFamilyGroups?.()]);
      showToast('Added family to group', 'success');
    } catch (err) {
      showToast(err?.message || 'Could not add family', 'error');
    } finally {
      setBusyFamilyId('');
    }
  };

  const handleRemoveFamily = async (familyId) => {
    if (!groupId || !familyId || busyFamilyId) return;
    setBusyFamilyId(familyId);
    try {
      await removeFamilyFromGroup(groupId, familyId);
      await Promise.all([loadDetail(), lib.refreshFamilyGroups?.()]);
      showToast('Removed family from group', 'success');
    } catch (err) {
      showToast(err?.message || 'Could not remove family', 'error');
    } finally {
      setBusyFamilyId('');
    }
  };

  const handleDeleteGroup = async () => {
    if (!groupId || deleting) return;
    setDeleting(true);
    try {
      await deleteFamilyGroup(groupId);
      await lib.refreshFamilyGroups?.();
      showToast(`Deleted family group "${group?.name || ''}"`, 'success');
      onBack?.();
    } catch (err) {
      showToast(err?.message || 'Could not delete family group', 'error');
      setDeleting(false);
    }
  };

  if (loading && !group) {
    return (
      <div className="view">
        <div className="skeleton" style={{ height: 140, borderRadius: 18, marginBottom: 24 }} />
        <div className="masonry">
          {Array.from({ length: 6 }).map((_, idx) => (
            <div key={idx} className="skeleton" style={{ height: 220, borderRadius: 14 }} />
          ))}
        </div>
      </div>
    );
  }

  if (!group) {
    return (
      <div className="view">
        <button type="button" className="text-link" onClick={onBack}>
          <Icon name="back" size={16} /> All family groups
        </button>
        <div style={{ marginTop: 24 }}>
          <EmptyState
            icon="users"
            title="Family group not found"
            description="This family group may have been removed."
            action={
              <button type="button" className="btn btn--red btn--sm" onClick={onBack}>
                Back to family groups
              </button>
            }
          />
        </div>
      </div>
    );
  }

  return (
    <div className="view">
      <div style={{ marginBottom: 16 }}>
        <button type="button" className="text-link" onClick={onBack}>
          <Icon name="back" size={16} /> All family groups
        </button>
      </div>

      <div className="page-head">
        <div>
          <h1>{group.name}</h1>
          <p className="sub">
            {group.description ? `${group.description} · ` : ''}
            {groupFamilies.length} {groupFamilies.length === 1 ? 'family' : 'families'} ·{' '}
            {photos.length} {photos.length === 1 ? 'photo' : 'photos'}
          </p>
        </div>
        <div className="page-head__actions">
          <button
            type="button"
            className="btn btn--ghost"
            onClick={handleDeleteGroup}
            disabled={deleting}
          >
            <Icon name="trash" size={15} />
            {deleting ? 'Deleting…' : 'Delete group'}
          </button>
        </div>
      </div>

      <section className="family-section">
        <div className="family-section__head">
          <h2>Families ({groupFamilies.length})</h2>
        </div>

        {groupFamilies.length === 0 ? (
          <p className="family-muted">No families added yet. Pick families below to add them to {group.name}.</p>
        ) : (
          <div className="family-members">
            {groupFamilies.map((fam) => {
              const firstMember = (fam.members || [])[0];
              return (
                <div key={fam.id} className="family-member-chip">
                  <button
                    type="button"
                    className="family-member-chip__open"
                    onClick={() => onOpenFamily?.(fam.id)}
                  >
                    {firstMember ? (
                      <Avatar src={lib.avatarForPerson?.(firstMember.id)} name={fam.name} size={32} />
                    ) : (
                      <Icon name="users" size={18} />
                    )}
                    <span>
                      {fam.name} ({(fam.members || []).length})
                    </span>
                  </button>
                  <button
                    type="button"
                    className="family-member-chip__remove"
                    aria-label={`Remove ${fam.name} from ${group.name}`}
                    onClick={() => handleRemoveFamily(fam.id)}
                    disabled={busyFamilyId === fam.id}
                  >
                    ×
                  </button>
                </div>
              );
            })}
          </div>
        )}

        {allFamilies.length > 0 ? (
          <div className="family-add-panel">
            <div className="family-add-panel__head">
              <span className="field__label" style={{ margin: 0 }}>
                Add families to {group.name}
              </span>
              <input
                id="group-family-search"
                type="search"
                className="input"
                placeholder="Search families by name…"
                value={familySearch}
                onChange={(e) => setFamilySearch(e.target.value)}
                style={{ maxWidth: 260 }}
              />
            </div>

            {availableFamilies.length === 0 ? (
              <p className="family-muted">
                {allFamilies.length === groupFamilies.length
                  ? 'All families are already in this group.'
                  : `No remaining families match "${familySearch}".`}
              </p>
            ) : (
              <div className="family-people-picker">
                {availableFamilies.map((fam) => {
                  const firstMember = (fam.members || [])[0];
                  return (
                    <button
                      key={fam.id}
                      type="button"
                      className="family-person-pick"
                      onClick={() => handleAddFamily(fam.id)}
                      disabled={busyFamilyId === fam.id}
                      data-family-id={fam.id}
                    >
                      {firstMember ? (
                        <Avatar src={lib.avatarForPerson?.(firstMember.id)} name={fam.name} size={28} />
                      ) : (
                        <Icon name="users" size={16} />
                      )}
                      <span>{fam.name}</span>
                      <span className="family-person-pick__plus">+</span>
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        ) : null}
      </section>

      <section className="family-section">
        <div className="family-section__head">
          <h2>Photos ({photos.length})</h2>
        </div>

        {photos.length === 0 ? (
          <EmptyState
            icon="albums"
            title="No group photos yet"
            description={
              groupFamilies.length === 0
                ? 'Add families above to collect every photo their members appear in.'
                : 'No photos are currently tagged with members of these families.'
            }
          />
        ) : (
          <div className="masonry">
            {photos.map((photo, idx) => (
              <MomentCard
                key={photo.id}
                photo={photo}
                index={idx}
                onOpen={(item) => onOpenPhoto?.(item, photos)}
              />
            ))}
          </div>
        )}
      </section>
    </div>
  );
}
