// frontend/src/components/Timeline.jsx
import React, { useState, useEffect } from 'react';
import { fetchPhotoData } from '../MockData';

const Timeline = () => {
    const [events, setEvents] = useState([]);
    const [loading, setLoading] = useState(true);

    useEffect(() => {
        fetchPhotoData('timeline').then(data => {
            setEvents(data);
            setLoading(false);
        });
    }, []);

    return (
        <section id="timeline-view" style={styles.container}>
            <h2>🗓️ Timeline View</h2>
            {loading ? (
                <p>Loading timeline events...</p>
            ) : events.length === 0 ? (
                <p>No timeline events to display.</p>
            ) : (
                <div style={styles.timeline}>
                    {events.map((event, index) => (
                        <div key={event.id} style={styles.eventContainer}>
                            <div style={styles.dateMarker}>{event.date}</div>
                            <div style={styles.contentBox}>
                                <h3>{event.title}</h3>
                                <p>{event.description}</p>
                            </div>
                        </div>
                    ))}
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
    timeline: {
        position: 'relative',
        padding: '0 20px';
    },
    dateMarker: {
        position: 'absolute',
        left: '-70px',
        top: '10px',
        transform: 'translateY(-50%)',
        backgroundColor: '#007bff',
        color: 'white',
        padding: '10px 15px',
        borderRadius: '50%',
        zIndex: 10,
        fontSize: '0.9em',
        minWidth: '60px',
        textAlign: 'center',
        lineHeight: '1.2',
    },
    eventContainer: {
        display: 'flex',
        position: 'relative',
        padding: '20px 0 20px 20px',
        border-left: '3px solid #ccc',
        margin-left: '10px',
    },
    contentBox: {
        flexGrow: 1,
        background: '#fff',
        padding: '15px',
        borderRadius: '6px',
        boxShadow: '0 2px 4px rgba(0,0,0,0.05)',
    }
};

export default Timeline;
