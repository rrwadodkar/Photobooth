export interface Location {
  lat: number;
  lng: number;
  address?: string;
}

export interface Photo {
  id: string;
  url: string;
  timestamp: number; // Unix timestamp
  location: Location;
  title: string;
  description: string;
  tags: string[];
}
