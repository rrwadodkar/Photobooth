import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { fetchPhotos } from '../services/mockApi';
import { usePhotoStore } from '../store/usePhotoStore';

const MasonryGallery = () => {
  const { selectedPhoto, setSelectedPhoto } = usePhotoStore();
  
  // In a real app, QueryClient would be provided via a Context Provider at the root.
  // Using useQuery here assumes the provider is set up.
  const { data: photos, isLoading, error } = useQuery({
    queryKey: ['photos'],
    queryFn: fetchPhotos,
  });

  if (isLoading) return <div className="p-4">Loading Gallery...</div>;
  if (error) return <div className="p-4 text-red-500">Error loading photos.</div>;

  return (
    <div className="p-4">
      <h2 className="text-xl font-bold mb-4">Masonry Gallery</h2>
      <div className="columns-2 md:columns-3 lg:columns-4 gap-4 space-y-4">
        {photos?.map((photo) => (
          <div 
            key={photo.id} 
            className="break-inside-avoid mb-4 rounded-lg overflow-hidden bg-gray-200 shadow-lg cursor-pointer group"
            onClick={() => setSelectedPhoto(photo)}
          >
            <img 
              src={photo.url} 
              alt={photo.title} 
              className="w-full h-auto transition-transform group-hover:scale-105"
            />
            <div className="p-2 bg-white">
              <p className="font-semibold">{photo.title}</p>
              <p className="text-xs text-gray-500">{photo.location.address}</p>
            </div>
          </div>
        ))}
      </div>
      
      {selectedPhoto && (
        <div className="fixed bottom-4 right-4 bg-white p-4 shadow-xl border rounded-lg max-w-xs">
          <p className="font-bold">{selectedPhoto.title}</p>
          <p className="text-sm">{selectedPhoto.description}</p>
          <button 
            className="mt-2 text-blue-600"
            onClick={() => setSelectedPhoto(null)}
          >Close</button>
        </div>
      )}
    </div>
  );
};

export default MasonryGallery;
