import { create } from 'zustand';
import { Photo } from '../types';

interface PhotoState {
  selectedPhoto: Photo | null;
  setSelectedPhoto: (photo: Photo | null) => void;
}

export const usePhotoStore = create<PhotoState>((set) => ({
  selectedPhoto: null,
  setSelectedPhoto: (photo) => set({ selectedPhoto: photo }),
}));
