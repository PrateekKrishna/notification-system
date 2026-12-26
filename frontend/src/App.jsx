import React, { useState } from 'react';
import './App.css';
import PreferenceManager from './components/PreferenceManager';
import NotificationSender from './components/NotificationSender';
import UserRegistration from './components/UserRegistration';
import NavigationBar from './components/NavigationBar';
import UserList from './components/UserList';

const IS_DEMO = import.meta.env.VITE_DEMO_MODE === 'true';

function App() {
  const [activeTab, setActiveTab] = useState('register');

  return (
    <div className="min-h-screen mesh-bg flex flex-col items-center justify-start pt-12 p-4 lg:p-12 space-y-6">
      
      {IS_DEMO && (
        <p role="note" className="w-full max-w-3xl p-4 rounded-xl bg-amber-500/10 border border-amber-500/30 text-amber-200 text-sm text-center">
          Public demo: everyone can see the users registered here, so please enter made-up details.
          Messages are logged, not sent. Use a recipient that starts with &quot;fail&quot; to trigger retries.
        </p>
      )}

      <NavigationBar activeTab={activeTab} setActiveTab={setActiveTab} />
      
      <div className="w-full max-w-6xl flex justify-center items-start animate-fade-in relative transition-all duration-300">
        {activeTab === 'register' && <UserRegistration />}
        {activeTab === 'preferences' && <PreferenceManager />}
        {activeTab === 'send' && <NotificationSender />}
        {activeTab === 'dashboard' && <UserList />}
      </div>

    </div>
  )
}

export default App
