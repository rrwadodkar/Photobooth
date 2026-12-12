// frontend/src/MockData.js

/**
 * Mock data store for OpenPhoto components.
 * In a real application, this would be replaced by actual API calls using fetch or axios.
 */
export const fetchPhotoData = async (type = 'gallery') => {
    // Simulate network delay
    await new Promise(resolve => setTimeout(resolve, 500));

    const generateMockPhoto = (id, date, title, desc) => ({
        id: id,
        url: `/mock/photo-${id}.jpg`, // Mock URL
        alt: `Photo ${id}`,
        date: new Date(date).toLocaleDateString(),
        title: title,
        description: desc,
        // Simulate different aspect ratios for masonry
        ratio: Math.random() * 1.5 + 0.7, // between 0.7 and 2.2
    });

    if (type === 'gallery') {
        return [
            generateMockPhoto(1, '2026-01-01', 'First Day Shot', 'A beautiful start to the trip.'),
            generateMockPhoto(2, '2026-01-03', 'City Lights', 'Neon reflections on wet pavement.'),
            generateMockPhoto(3, '2026-01-05', 'Mountain Sunrise', 'The colors of dawn over the peaks.'),
            generateMockPhoto(4, '2026-01-10', 'Street Portrait', 'Capturing candid moments.'),
            generateMockPhoto(5, '2026-01-15', 'Forest Path', 'Golden hour in the woods.'),
            generateMockPhoto(6, '2026-01-20', 'Group Shot', 'Friends enjoying the view together.'),
        ];
    } else if (type === 'timeline') {
        return [
            { id: 1, date: '2026-01-01', title: 'Arrival', description: 'Landed safely and started exploring.' },
            { id: 2, date: '2026-01-03', title: 'Museum Visit', description: 'Spent the day exploring modern art exhibits.' },
            { id: 3, date: '2026-01-05', title: 'Hiking Trip', description: 'Reached the summit with great views.' },
            { id: 4, date: '2026-01-10', title: 'Local Market', description: 'Found some unique local crafts and foods.' },
            { id: 5, date: '2026-01-15', title: 'Sunset Picnic', description: 'Enjoyed a peaceful evening overlooking the water.' },
        ];
    } else if (type === 'map') {
        // Mock data for map pins
        return [
            { id: 101, lat: 34.0522, lng: -118.2437, name: 'City Center', description: 'Initial drop point.' },
            { id: 102, lat: 34.1000, lng: -118.3000, name: 'Park Entrance', description: 'Area of historical interest.' },
            { id: 103, lat: 34.0000, lng: -118.1500, name: 'Mountain View', description: 'Best view point.' },
        ];
    }
    return [];
};
