import { Photo } from '../types';

const MOCK_PHOTOS: Photo[] = [
  {
    id: '1',
    url: 'https://images.unsplash.com/photo-1506744038136-4627383a5102',
    timestamp: 1700000000000,
    location: { lat: 37.7749, lng: -122.4029, address: 'San Francisco, CA' },
    title: 'Golden Gate Bridge',
    description: 'A beautiful day at the bridge.',
    tags: ['nature', 'architecture']
  },
  {
    id: '2',
    url: 'https://images.unsplash.com/photo-1493246507139-98532546e671',
    timestamp: 1700100000000,
    location: { lat: 40.7128, lng: -74.0060, address: 'New York, NY' },
    title: 'NYC Skyline',
    description: 'The city that never sleeps.',
    tags: ['city', 'night']
  },
  {
    id: '3',
    url: 'https://images.unsplash.com/photo-1518770660543-28293043d134',
    timestamp: 1700200000000,
    location: { lat: 34.0522, lng: -118.2437, address: 'Los Angeles, CA' },
    title: 'LA Palm Trees',
    description: 'Sunny vibes in LA.',
    tags: ['summer', 'palm']
  },
  {
    id: '4',
    url: 'https://images.unsplash.com/photo-1476513125450-47bd6054c13e',
    timestamp: 1700300000000,
    location: { lat: 48.8566, lng: 2.3522, address: 'Paris, France' },
    title: 'Eiffel Tower',
    description: 'Romantic views of Paris.',
    tags: ['europe', 'travel']
  },
  {
    id: '5',
    url: 'https://images.unsplash.com/photo-1501785682301-4656d1725161',
    timestamp: 1700400000000,
    location: { lat: 51.5074, lng: -0.1278, address: 'London, UK' },
    title: 'Big Ben',
    description: 'Historic landmark in London.',
    tags: ['uk', 'history']
  },
  {
    id: '6',
    url: 'https://images.unsplash.com/photo-1523940541745-19b869435045',
    timestamp: 1700500000000,
    location: { lat: 35.6895, lng: 139.6917, address: 'Tokyo, Japan' },
    title: 'Tokyo Neon',
    description: 'Vibrant neon lights of Tokyo.',
    tags: ['japan', 'neon']
  },
  {
    id: '7',
    url: 'https://images.unsplash.com/photo-15011085 детьми.png', // Just a placeholder
    timestamp: 1700600000000,
    location: { lat: -23.5505, lng: -46.6333, address: 'Sao Paulo, Brazil' },
    title: 'Sao Paulo Street',
    description: 'Vibrant local life.',
    tags: ['brazil', 'street']
  },
  {
    id: '8',
    url: 'https://images.unsplash.com/photo-1502602898657-3581f2320d9e',
    timestamp: 1700700000000,
    location: { lat: 45.4215, lng: -75.6972, address: 'Ottawa, Canada' },
    title: 'Ottawa Winter',
    description: 'Snowy streets of Canada.',
    tags: ['canada', 'winter']
  },
  {
    id: '9',
    url: 'https://images.unsplash.com/photo-1514565131817-d183206d303d',
    timestamp: 1700800000000,
    location: { lat: 25.2048, lng: 55.2741, address: 'Dubai, UAE' },
    title: 'Dubai Architecture',
    description: 'Modern marvels in the desert.',
    tags: ['dubai', 'modern']
  },
  {
    id: '10',
    url: 'https://images.unsplash.com/photo-1534067783441-77ec67c80a6c',
    timestamp: 1700900000000,
    location: { lat: 28.6139, lng: 77.2090, address: 'Delhi, India' },
    title: 'Delhi Heritage',
    description: 'Historical architecture.',
    tags: ['india', 'heritage']
  },
  {
    id: '11',
    url: 'https://images.unsplash.com/photo-1534447100103-9f4e2315c33d',
    timestamp: 1701000000000,
    location: { lat: 39.9042, lng: 116.4074, address: 'Beijing, China' },
    title: 'Great Wall',
    description: 'Endless views of the wall.',
    tags: ['china', 'nature']
  },
  {
    id: '12',
    url: 'https://images.unsplash.com/photo-1510270100741-4d0c3df5137e',
    timestamp: 1701100000000,
    location: { lat: -33.8688, lng: 151.2093, address: 'Sydney, Australia' },
    title: 'Opera House',
    description: 'Iconic Sydney Opera House.',
    tags: ['australia', 'iconic']
  },
];

export const fetchPhotos = async (): Promise<Photo[]> => {
  // Simulate network delay
  await new Promise(resolve => setTimeout(resolve, 800));
  return MOCK_PHOTOS;
};
