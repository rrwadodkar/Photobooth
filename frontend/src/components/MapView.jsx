// frontend/src/components/MapView.jsx
import React, { useState, useEffect } from 'react';
import { fetchPhotoData } from '../MockData';

const MapView = () => {
    const [pins, setPins] = useState([]);
    const [loading, setLoading] = useState(true);

    useEffect(() => {
        fetchPhotoData('map').then(data => {
            setPins(data);
            setLoading(false);
        });
    }, []);

    return (
        <section id="map-view" style={styles.container}>
            <h2>🗺️ Map View (Geo-location Pins)</h2>
            {loading ? (
                <p>Loading map data...</p>
            ) : pins.length === 0 ? (
                <p>No pins recorded on the map.</p>
            ) : (
                <div style={styles.mapContainer}>
                    {/* Mock Map Image/Container */}
                    <div style={styles.mapBackground}>
                        {/* In a real app, this would be an <iframe /> or a <Canvas /> */}
                        <p style={{padding: '20px', color: '#555'}}>
                            [Simulated Map Background: OpenPhoto Geo View]
                        </p>
                    </div>
                    
                    {/* Mock Pins */}
                    <div style={styles.pinContainer}>
                        {pins.map((pin) => (
                            <div key={pin.id} style={styles.pinWrapper}>
                                <div style={styles.pinMarker} title={`${pin.name}: ${pin.description}`}>
                                    <span style={{fontSize: '1.2em'}}>📍</span>
                                </div>
                                <div style={styles.infoBox}>
                                    <h4 style={{margin: '0', color: '#007bff'}}>{pin.name}</h4>
                                    <p style={{margin: '5px 0 0', fontSize: '0.9em'}}>{pin.description}</p>
                                    <small>Coords: ({pin.lat.toFixed(3)}, {pin.lng.toFixed(3)})</small>
                                </div>
                            </div>
                        ))}
                    </div>
                </div>
            )}
        </section>
    );
};

// Simple CSS-in-JS style definitions
const styles = {
    container: {
        padding: '20px',
        backgroundColor: '#f9f9f9',
        borderRadius: '8px',
        marginBottom: '30px',
    },
    mapContainer: {
        position: 'relative',
        height: '500px',
        border: '1px solid #ccc',
        borderRadius: '8px',
        overflow: 'hidden',
    },
    mapBackground: {
        height: '100%',
        width: '100%',
        backgroundColor: '#e6e6e6',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        textAlign: 'center',
        color: '#777',
    },
    pinContainer: {
        position: 'absolute',
        top: '10px',
        left: '10px',
        right: '10px',
        bottom: '10px',
        pointerEvents: 'none'
    },
    pinWrapper: {
        position: 'absolute',
        cursor: 'pointer',
        textAlign: 'center',
        transform: 'translate(-50%, -50%)',
        transition: 'transform 0.2s',
        zIndex: 5,
    },
    pinMarker: {
        position: 'absolute',
        top: '0',
        left: '0',
        transform: 'translate(-50%, -50%)',
        background: 'red',
        borderRadius: '50%',
        width: '20px',
        height: '20px',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        color: 'white',
        boxShadow: '0 0 5px rgba(0,0,0,0.5)',
    },
    infoBox: {
        position: 'absolute',
        bottom: '100%',
        left: '50%',
        transform: 'translate(-50%, 10px)',
        backgroundColor: 'white',
        padding: '10px',
        borderRadius: '8px',
        boxShadow: '0 4px 12px rgba(0,0,0,0.15)',
        maxWidth: '200px',
        whiteSpace: 'nowrap',
        textOverflow: 'ellipsis',
        pointerEvents: 'none'
    }
};

export default MapView;
