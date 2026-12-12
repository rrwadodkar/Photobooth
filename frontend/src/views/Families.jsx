import { useCallback, useEffect, useMemo, useState } from 'react';
import { useLibrary } from '../state/library';
import {
  addFamilyMember,
  authPhotoUrl,
  createFamily,
  deleteFamily,
  fetchFamilyDetail,
  photoUrl,
  removeFamilyMember,
} from '../lib/api';
import MomentCard from '../components/MomentCard';
import Modal from '../components/ui/Modal';
import { Avatar } from '../components/ui/Avatar';
import { EmptyState } from '../components/ui/EmptyState';
import { Icon } from '../components/ui/Icon';
import { useToast } from '../components/ui/Toast';

export function decoratePhotos(list) {
  return (list || []).map((p) => {
    const fallback = photoUrl(p.id, 'thumb');
    const url = p.url ? authPhotoUrl(p) : fallback;
    return {
      ...p,
      url,
      thumbnail: url,
      thumb: url,
    };
  });
}

/**
 * Families — group people into families and browse all photos where family members are tagged.
 */
export default function Families({
  familyId,
  onOpenFamily,
  onBack,
  onOpenPerson,
  onOpenPhoto,
}) {
  if (familyId) {
    return (
      <FamilyDetail
        familyId={familyId}
        onBack={onBack}
        onOpenPerson={onOpenPerson}
        onOpenPhoto={onOpenPhoto}
      />
    );
  }

  return <FamiliesDirectory onOpenFamily={onOpenFamily} />;
}

function FamiliesDirectory({ onOpenFamily }) {
  const lib = useLibrary();
  const { showToast } = useToast();
  const families = lib.families ?? [];
  const people = lib.people ?? [];

  const [createOpen, setCreateOpen] = useState(false);
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [selectedPersonIds, setSelectedPersonIds] = useState([]);
  const [personSearch, setPersonSearch] = useState('');
  const [busy, setBusy] = useState(false);

  const filteredPeople = useMemo(() => {
    const q = personSearch.trim().toLowerCase();
    if (!q) return people;
    return people.filter((p) => (p.name || '').toLowerCase().includes(q));
  }, [people, personSearch]);

  const toggleInitialPerson = (personId) => {
    setSelectedPersonIds((prev) =>
      prev.includes(personId) ? prev.filter((id) => id !== personId) : [...prev, personId],
    );
  };

  const resetModal = () => {
    setName('');
    setDescription('');
    setSelectedPersonIds([]);
    setPersonSearch('');
  };

  const handleCreate = async (e) => {
    e.preventDefault();
    const trimmed = name.trim();
    if (!trimmed || busy) return;
    setBusy(true);
    try {
      const created = await createFamily({
        name: trimmed,
        description: description.trim(),
        person_ids: selectedPersonIds,
      });
      await lib.refreshFamilies?.();
      showToast(`Created family "${created.name}"`, 'success');
      setCreateOpen(false);
      resetModal();
      onOpenFamily?.(created.id);
    } catch (err) {
      showToast(err?.message || 'Failed to create family', 'error');
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="view">
      <div className="page-head">
        <div>
          <h1>Families</h1>
          <p className="sub">
            {families.length} {families.length === 1 ? 'family' : 'families'} · click any family to see members and photos together
          </p>
        </div>
        <div className="page-head__actions">
          <button
            id="create-family-btn"
            type="button"
            className="btn btn--red"
            onClick={() => setCreateOpen(true)}
          >
            <Icon name="plus" size={16} />
            New family
          </button>
        </div>
      </div>

      {families.length === 0 ? (
        <EmptyState
          icon="users"
          title="No families yet"
          description="Create a family and add people to view all photos where any member appears."
          action={
            <button type="button" className="btn btn--red btn--sm" onClick={() => setCreateOpen(true)}>
              Create family
            </button>
          }
        />
      ) : (
        <div className="families-grid">
          {families.map((family) => {
            const members = family.members || [];
            return (
              <button
                key={family.id}
                type="button"
                className="family-card"
                onClick={() => onOpenFamily?.(family.id)}
              >
                <div className="family-card__avatars">
                  {members.length > 0 ? (
                    members.slice(0, 5).map((member) => (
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
                  {members.length > 5 ? (
                    <span className="family-card__more">+{members.length - 5}</span>
                  ) : null}
                </div>
                <div className="family-card__body">
                  <h3>{family.name}</h3>
                  {family.description ? (
                    <p className="family-card__desc">{family.description}</p>
                  ) : null}
                  <div className="family-card__meta">
                    <span>
                      {members.length} {members.length === 1 ? 'member' : 'members'}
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
        title="New family"
        description="Name a family and optionally select people to include."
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
              id="submit-create-family"
              type="submit"
              form="create-family-form"
              className="btn btn--red"
              disabled={busy || !name.trim()}
            >
              {busy ? 'Creating…' : 'Create family'}
            </button>
          </div>
        }
      >
        <form id="create-family-form" onSubmit={handleCreate} style={{ display: 'grid', gap: 14 }}>
          <div className="field">
            <label className="field__label" htmlFor="family-name-input">
              Family name
            </label>
            <input
              id="family-name-input"
              type="text"
              className="input"
              placeholder="e.g. Miller Family"
              value={name}
              onChange={(e) => setName(e.target.value)}
              autoFocus
            />
          </div>

          <div className="field">
            <label className="field__label" htmlFor="family-description-input">
              Description (optional)
            </label>
            <input
              id="family-description-input"
              type="text"
              className="input"
              placeholder="Immediate family, cousins, etc."
              value={description}
              onChange={(e) => setDescription(e.target.value)}
            />
          </div>

          {people.length > 0 ? (
            <div className="field">
              <label className="field__label" htmlFor="create-family-people-search">
                Add people ({selectedPersonIds.length} selected)
              </label>
              {people.length > 6 ? (
                <input
                  id="create-family-people-search"
                  type="search"
                  className="input"
                  placeholder="Search people by name…"
                  value={personSearch}
                  onChange={(e) => setPersonSearch(e.target.value)}
                  style={{ marginBottom: 8 }}
                />
              ) : null}
              <div className="family-people-picker">
                {filteredPeople.map((person) => {
                  const checked = selectedPersonIds.includes(person.id);
                  return (
                    <button
                      key={person.id}
                      type="button"
                      className={`family-person-pick${checked ? ' is-selected' : ''}`}
                      onClick={() => toggleInitialPerson(person.id)}
                      aria-pressed={checked}
                    >
                      <Avatar src={lib.avatarForPerson?.(person.id)} name={person.name} size={28} />
                      <span>{person.name}</span>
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

export function FamilyDetail({ familyId, onBack, onOpenPerson, onOpenPhoto }) {
  const lib = useLibrary();
  const { showToast } = useToast();
  const people = lib.people ?? [];

  const [family, setFamily] = useState(null);
  const [photos, setPhotos] = useState([]);
  const [loading, setLoading] = useState(true);
  const [busyMemberId, setBusyMemberId] = useState('');
  const [deleting, setDeleting] = useState(false);
  const [personSearch, setPersonSearch] = useState('');

  const loadDetail = useCallback(async () => {
    if (!familyId) return;
    setLoading(true);
    try {
      const detail = await fetchFamilyDetail(familyId);
      setFamily(detail.family || null);
      setPhotos(decoratePhotos(detail.photos || []));
    } catch (err) {
      showToast(err?.message || 'Failed to load family', 'error');
    } finally {
      setLoading(false);
    }
  }, [familyId, showToast]);

  useEffect(() => {
    loadDetail();
  }, [loadDetail]);

  const members = family?.members || [];
  const memberIdSet = useMemo(() => new Set(members.map((m) => m.id)), [members]);

  const availablePeople = useMemo(() => {
    const q = personSearch.trim().toLowerCase();
    return people
      .filter((p) => !memberIdSet.has(p.id))
      .filter((p) => !q || (p.name || '').toLowerCase().includes(q));
  }, [people, memberIdSet, personSearch]);

  const handleAddPerson = async (personId) => {
    if (!familyId || !personId || busyMemberId) return;
    setBusyMemberId(personId);
    try {
      await addFamilyMember(familyId, personId);
      await Promise.all([loadDetail(), lib.refreshFamilies?.()]);
      showToast('Added person to family', 'success');
    } catch (err) {
      showToast(err?.message || 'Could not add person', 'error');
    } finally {
      setBusyMemberId('');
    }
  };

  const handleRemovePerson = async (personId) => {
    if (!familyId || !personId || busyMemberId) return;
    setBusyMemberId(personId);
    try {
      await removeFamilyMember(familyId, personId);
      await Promise.all([loadDetail(), lib.refreshFamilies?.()]);
      showToast('Removed person from family', 'success');
    } catch (err) {
      showToast(err?.message || 'Could not remove person', 'error');
    } finally {
      setBusyMemberId('');
    }
  };

  const handleDeleteFamily = async () => {
    if (!familyId || deleting) return;
    setDeleting(true);
    try {
      await deleteFamily(familyId);
      await lib.refreshFamilies?.();
      showToast(`Deleted family "${family?.name || ''}"`, 'success');
      onBack?.();
    } catch (err) {
      showToast(err?.message || 'Could not delete family', 'error');
      setDeleting(false);
    }
  };

  if (loading && !family) {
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

  if (!family) {
    return (
      <div className="view">
        <button type="button" className="text-link" onClick={onBack}>
          <Icon name="back" size={16} /> All families
        </button>
        <div style={{ marginTop: 24 }}>
          <EmptyState
            icon="users"
            title="Family not found"
            description="This family may have been removed."
            action={
              <button type="button" className="btn btn--red btn--sm" onClick={onBack}>
                Back to families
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
          <Icon name="back" size={16} /> All families
        </button>
      </div>

      <div className="page-head">
        <div>
          <h1>{family.name}</h1>
          <p className="sub">
            {family.description ? `${family.description} · ` : ''}
            {members.length} {members.length === 1 ? 'member' : 'members'} ·{' '}
            {photos.length} {photos.length === 1 ? 'photo' : 'photos'}
          </p>
        </div>
        <div className="page-head__actions">
          <button
            type="button"
            className="btn btn--ghost"
            onClick={handleDeleteFamily}
            disabled={deleting}
          >
            <Icon name="trash" size={15} />
            {deleting ? 'Deleting…' : 'Delete family'}
          </button>
        </div>
      </div>

      <section className="family-section">
        <div className="family-section__head">
          <h2>Members ({members.length})</h2>
        </div>

        {members.length === 0 ? (
          <p className="family-muted">No people added yet. Pick people below to add them to {family.name}.</p>
        ) : (
          <div className="family-members">
            {members.map((member) => (
              <div key={member.id} className="family-member-chip">
                <button
                  type="button"
                  className="family-member-chip__open"
                  onClick={() => onOpenPerson?.(member.id)}
                >
                  <Avatar src={lib.avatarForPerson?.(member.id)} name={member.name} size={32} />
                  <span>{member.name}</span>
                </button>
                <button
                  type="button"
                  className="family-member-chip__remove"
                  aria-label={`Remove ${member.name} from ${family.name}`}
                  onClick={() => handleRemovePerson(member.id)}
                  disabled={busyMemberId === member.id}
                >
                  ×
                </button>
              </div>
            ))}
          </div>
        )}

        {people.length > 0 ? (
          <div className="family-add-panel">
            <div className="family-add-panel__head">
              <span className="field__label" style={{ margin: 0 }}>
                Add people to {family.name}
              </span>
              <input
                id="family-person-search"
                type="search"
                className="input"
                placeholder="Search people by name…"
                value={personSearch}
                onChange={(e) => setPersonSearch(e.target.value)}
                style={{ maxWidth: 260 }}
              />
            </div>

            {availablePeople.length === 0 ? (
              <p className="family-muted">
                {people.length === members.length
                  ? 'All people in your library are already in this family.'
                  : `No remaining people match "${personSearch}".`}
              </p>
            ) : (
              <div className="family-people-picker">
                {availablePeople.map((person) => (
                  <button
                    key={person.id}
                    type="button"
                    className="family-person-pick"
                    onClick={() => handleAddPerson(person.id)}
                    disabled={busyMemberId === person.id}
                    data-person-id={person.id}
                  >
                    <Avatar src={lib.avatarForPerson?.(person.id)} name={person.name} size={28} />
                    <span>{person.name}</span>
                    <span className="family-person-pick__plus">+</span>
                  </button>
                ))}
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
            title="No family photos yet"
            description={
              members.length === 0
                ? 'Add people to this family above to collect every photo they are tagged in.'
                : 'No photos are currently tagged with members of this family.'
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
