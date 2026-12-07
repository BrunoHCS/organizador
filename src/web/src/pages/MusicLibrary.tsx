import { useCallback, useEffect, useMemo, useState, useRef, type FormEvent } from 'react';
import './phase-five.css';
import { DismissibleError } from './DismissibleError';

type Track = {
  id: number; name: string; title: string; artist: string; album: string;
  albumArtist: string; genre: string; year: number; track: number; disc: number;
  path: string; size: number; duration: number;
};
type GroupOption = { name: string; count: number };
type AlbumChoice = GroupOption & { value: string; label: string };
type Playlist = { id: number; name: string; count: number };

const NO_ALBUM = '__without_album__';
const ALBUMS_PER_PAGE = 9;

export function MusicLibrary() {
  const [tracks, setTracks] = useState<Track[]>([]);
  const [artists, setArtists] = useState<GroupOption[]>([]);
  const [albums, setAlbums] = useState<GroupOption[]>([]);
  const [untaggedAlbumCount, setUntaggedAlbumCount] = useState(0);
  const [playlists, setPlaylists] = useState<Playlist[]>([]);
  const [playlistTracks, setPlaylistTracks] = useState<Track[]>([]);
  const [artist, setArtist] = useState('');
  const [album, setAlbum] = useState('');
  const [query, setQuery] = useState('');
  const [page, setPage] = useState(1);
  const [albumPage, setAlbumPage] = useState(1);
  const [total, setTotal] = useState(0);
  const [newPlaylist, setNewPlaylist] = useState('');
  const [playlistTarget, setPlaylistTarget] = useState('');
  const [selectedPlaylist, setSelectedPlaylist] = useState<Playlist | null>(null);
  const [error, setError] = useState('');

  const load = useCallback(async () => {
    try {
      const params = new URLSearchParams({ page: String(page), pageSize: '100' });
      if (artist) params.set('artist', artist);
      if (album) params.set('album', album);
      if (query.trim()) params.set('q', query.trim());
      const [musicResponse, playlistResponse] = await Promise.all([
        fetch('/api/music?' + params),
        fetch('/api/playlists'),
      ]);
      if (!musicResponse.ok || !playlistResponse.ok) throw new Error('Não foi possível carregar as músicas.');
      const music = await musicResponse.json();
      const playlistData = await playlistResponse.json();
      setTracks(music.tracks || []);
      setTotal(music.total || 0);
      setArtists(music.artists || []);
      setAlbums(music.albums || []);
      setUntaggedAlbumCount(music.untaggedAlbumCount || 0);
      setPlaylists(playlistData.playlists || []);
      setError('');
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Falha ao carregar músicas.');
    }
  }, [artist, album, query, page]);

  useEffect(() => { void load(); }, [load]);
  useEffect(() => {
    const update = () => void load();
    window.addEventListener('catalog-updated', update);
    return () => window.removeEventListener('catalog-updated', update);
  }, [load]);

  const albumChoices = useMemo<AlbumChoice[]>(() => {
    const choices = albums.map((entry) => ({ ...entry, value: entry.name, label: entry.name }));
    if (untaggedAlbumCount > 0) {
      choices.push({ name: 'Sem álbum identificado', value: NO_ALBUM, label: 'Sem álbum identificado', count: untaggedAlbumCount });
    }
    return choices;
  }, [albums, untaggedAlbumCount]);

  const visibleAlbums = useMemo(
    () => albumChoices.slice((albumPage - 1) * ALBUMS_PER_PAGE, albumPage * ALBUMS_PER_PAGE),
    [albumChoices, albumPage],
  );
  const albumPages = Math.max(1, Math.ceil(albumChoices.length / ALBUMS_PER_PAGE));
  const visibleTracks = selectedPlaylist ? playlistTracks : tracks;
  const visibleTotal = selectedPlaylist ? playlistTracks.length : total;
  const showTrackResults = Boolean(selectedPlaylist || album || query.trim());

  const grouped = useMemo(() => {
    if (selectedPlaylist) return [{ name: selectedPlaylist.name, tracks: visibleTracks }];
    const groups = new Map<string, { name: string; tracks: Track[] }>();
    for (const track of visibleTracks) {
      const name = track.album.trim() || 'Sem álbum identificado';
      const key = name.toLocaleLowerCase();
      const group = groups.get(key) || { name, tracks: [] };
      group.tracks.push(track);
      groups.set(key, group);
    }
    return [...groups.values()];
  }, [visibleTracks, selectedPlaylist]);

  const play = (list: Track[], startIndex = 0) => {
    window.dispatchEvent(new CustomEvent('play-audio', { detail: { tracks: list, startIndex } }));
  };
  const submit = (event: FormEvent) => event.preventDefault();
  const createPlaylist = async (event: FormEvent) => {
    event.preventDefault();
    if (!newPlaylist.trim()) return;
    const response = await fetch('/api/playlists', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name: newPlaylist }),
    });
    if (!response.ok) {
      setError('Não foi possível criar a playlist. O nome pode já estar em uso.');
      return;
    }
    setNewPlaylist('');
    await load();
  };
  const addToPlaylist = async (track: Track) => {
    if (!playlistTarget) return;
    const response = await fetch('/api/playlists/' + playlistTarget + '/items', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ itemId: track.id }),
    });
    if (!response.ok) {
      setError('A faixa já está nessa playlist ou a playlist não existe.');
      return;
    }
    await load();
  };
  const openPlaylist = async (playlist: Playlist) => {
    try {
      const response = await fetch('/api/playlists/' + playlist.id);
      if (!response.ok) throw new Error();
      const data = await response.json();
      setSelectedPlaylist(playlist);
      setPlaylistTracks(data.tracks || []);
      setAlbum(''); setQuery(''); setPage(1); setError('');
    } catch {
      setError('Não foi possível abrir a playlist.');
    }
  };
  const removePlaylist = async (playlist: Playlist) => {
    if (!window.confirm('Remover a playlist “' + playlist.name + '”?')) return;
    await fetch('/api/playlists/' + playlist.id, { method: 'DELETE' });
    if (selectedPlaylist?.id === playlist.id) setSelectedPlaylist(null);
    await load();
  };

  return (
    <section id="musicas" className="phase-five-section music-library" aria-labelledby="music-title">
      <div className="phase-five-heading">
        <div>
          <p className="eyebrow">OUVIR E ORGANIZAR</p>
          <h2 id="music-title">Músicas</h2>
          <p>Faixas agrupadas por álbum e artista, direto do seu SSD.</p>
        </div>
        {showTrackResults && visibleTracks.length > 0 && (
          <button className="phase-five-primary" onClick={() => play(visibleTracks)}>▶ Reproduzir esta lista</button>
        )}
      </div>

      <DismissibleError message={error} onDismiss={() => setError('')} className="phase-five-error" />

      <form className="music-filters" onSubmit={submit}>
        <label className="phase-five-search">Buscar músicas
          <input
            value={query}
            onChange={(event) => { setQuery(event.target.value); setSelectedPlaylist(null); setPage(1); }}
            placeholder="Faixa, artista ou álbum"
          />
        </label>
        <label>Artista
          <select value={artist} onChange={(event) => {
            setArtist(event.target.value); setAlbum(''); setSelectedPlaylist(null); setPlaylistTracks([]); setPage(1); setAlbumPage(1);
          }}>
            <option value="">Todos</option>
            {artists.map((entry) => <option value={entry.name} key={entry.name}>{entry.name} ({entry.count})</option>)}
          </select>
        </label>
        <label>Álbum
          <select value={album} onChange={(event) => { setAlbum(event.target.value); setSelectedPlaylist(null); setPlaylistTracks([]); setPage(1); }}>
            <option value="">Escolha um álbum…</option>
            {albumChoices.map((entry) => (
              <option value={entry.value} key={entry.value}>{entry.label} ({entry.count})</option>
            ))}
          </select>
        </label>
      </form>

      <div className="playlist-tools">
        <div><p className="eyebrow">SUAS FILAS SALVAS</p><h3>Playlists salvas ({playlists.length})</h3></div>
        <form onSubmit={createPlaylist}>
          <input
            value={newPlaylist}
            onChange={(event) => setNewPlaylist(event.target.value)}
            maxLength={80}
            placeholder="Nome da playlist"
            aria-label="Nome da nova playlist"
          />
          <button className="phase-five-secondary" type="submit">＋ Criar</button>
        </form>
      </div>
      {playlists.length ? (
        <ul className="playlist-list" aria-label="Playlists salvas">
          {[...playlists].sort((a, b) => a.name.localeCompare(b.name, 'pt-BR')).map((playlist) => (
            <li className={selectedPlaylist?.id === playlist.id ? 'selected' : ''} key={playlist.id}>
              <button className={selectedPlaylist?.id === playlist.id ? 'selected' : ''} aria-pressed={selectedPlaylist?.id === playlist.id} onClick={() => void openPlaylist(playlist)}>
                <strong>{playlist.name}</strong>
                <small>{playlist.count} faixas{selectedPlaylist?.id === playlist.id ? ' · selecionada' : ''}</small>
              </button>
              <button className="phase-five-link danger" onClick={() => void removePlaylist(playlist)}>Remover</button>
            </li>
          ))}
        </ul>
      ) : (
        <p className="phase-five-muted">Crie uma playlist e adicione faixas usando o menu ao lado de cada música.</p>
      )}

      {showTrackResults ? (
        <>
          {(selectedPlaylist || album) && (
            <div className="music-detail-heading">
              <h3>{selectedPlaylist ? selectedPlaylist.name : album === NO_ALBUM ? 'Sem álbum identificado' : album}</h3>
              <button className="phase-five-link" onClick={() => {
                if (selectedPlaylist) { setSelectedPlaylist(null); setPlaylistTracks([]); }
                setAlbum(''); setPage(1);
              }}>← {selectedPlaylist ? 'Voltar às playlists' : 'Voltar aos álbuns'}</button>
            </div>
          )}
          {!visibleTracks.length ? (
            <div className="phase-five-empty"><strong>{selectedPlaylist ? 'Playlist vazia' : 'Nenhuma música encontrada'}</strong><span>{selectedPlaylist ? 'Adicione faixas à playlist usando o menu de cada álbum.' : 'Altere os filtros para ver outras faixas.'}</span></div>
          ) : (
            <div className={'music-album-groups' + (selectedPlaylist || album ? ' music-album-groups-single' : '')}>
              {grouped.map((group) => (
                <section className="music-album" key={group.name.toLocaleLowerCase()}>
                  <header>
                    <img
                      src={'/api/music/' + group.tracks[0].id + '/cover'}
                      alt={'Capa de ' + group.name}
                      onError={(event) => { event.currentTarget.style.display = 'none'; }}
                    />
                    <div>
                      <p className="eyebrow">
                        {[...new Map(group.tracks.filter((track) => track.artist.trim()).map((track) => [track.artist.trim().toLocaleLowerCase(), track.artist.trim()])).values()].join(', ') || 'ARTISTA DESCONHECIDO'}
                      </p>
                      <h3>{group.name}</h3>
                      <small>{group.tracks.length} faixa{group.tracks.length === 1 ? '' : 's'}{group.tracks[0]?.year ? ' · ' + group.tracks[0].year : ''}</small>
                    </div>
                    <button className="phase-five-secondary" onClick={() => play(group.tracks)}>{selectedPlaylist ? '▶ Playlist' : '▶ Álbum'}</button>
                  </header>
                  <ol>
                    {group.tracks.map((track, index) => (
                      <li key={track.id}>
                        <button className="music-play" onClick={() => play(group.tracks, index)} aria-label={'Reproduzir ' + (track.title || track.name)}>▶</button>
                        <span className="music-track-copy">
                          <strong>{track.track ? track.track + '. ' : ''}{track.title || track.name}</strong>
                          <small>{track.artist || 'Artista desconhecido'}{track.genre ? ' · ' + track.genre : ''}</small>
                        </span>
                        <select
                          aria-label={'Adicionar ' + (track.title || track.name) + ' a uma playlist'}
                          value={playlistTarget}
                          onChange={(event) => setPlaylistTarget(event.target.value)}
                        >
                          <option value="">Playlist…</option>
                          {playlists.map((value) => <option key={value.id} value={value.id}>{value.name}</option>)}
                        </select>
                        <button className="phase-five-link" disabled={!playlistTarget} onClick={() => void addToPlaylist(track)}>Adicionar</button>
                        <small className="music-file-name">{track.name}</small>
                      </li>
                    ))}
                  </ol>
                </section>
              ))}
            </div>
          )}
          {!selectedPlaylist && total > 100 && (
            <div className="phase-five-pagination">
              <button className="phase-five-secondary" disabled={page <= 1} onClick={() => setPage((value) => value - 1)}>← Anterior</button>
              <span>Página {page} de {Math.ceil(visibleTotal / 100)} · {visibleTotal} faixas</span>
              <button className="phase-five-secondary" disabled={page * 100 >= total} onClick={() => setPage((value) => value + 1)}>Próxima →</button>
            </div>
          )}
        </>
      ) : (
        <div className="music-album-browser">
          <div className="music-album-browser-heading">
            <div><p className="eyebrow">BIBLIOTECA</p><h3>Explore por álbum</h3></div>
            <span>{albumChoices.length} grupos</span>
          </div>
          {untaggedAlbumCount > 0 && (
            <p className="music-untagged-note">
              {untaggedAlbumCount} faixa{untaggedAlbumCount === 1 ? '' : 's'} sem álbum nas tags ID3 aparece{untaggedAlbumCount === 1 ? '' : 'm'} no grupo “Sem álbum identificado”.
            </p>
          )}
          {!visibleAlbums.length ? (
            <div className="phase-five-empty">
              <strong>Nenhum álbum encontrado</strong>
              <span>Varra a biblioteca para indexar músicas com tags ID3.</span>
            </div>
          ) : (
            <div className="music-album-browser-grid">
              {visibleAlbums.map((choice) => (
                <button className="music-album-choice" key={choice.value} onClick={() => { setAlbum(choice.value); setPage(1); }}>
                  <strong>{choice.label}</strong><small>{choice.count} faixa{choice.count === 1 ? '' : 's'}</small>
                </button>
              ))}
            </div>
          )}
          {albumPages > 1 && (
            <div className="phase-five-pagination">
              <button className="phase-five-secondary" disabled={albumPage <= 1} onClick={() => setAlbumPage((value) => value - 1)}>← Anterior</button>
              <span>Página {albumPage} de {albumPages}</span>
              <button className="phase-five-secondary" disabled={albumPage >= albumPages} onClick={() => setAlbumPage((value) => value + 1)}>Próxima →</button>
            </div>
          )}
        </div>
      )}
    </section>
  );
}

type AudioTrack = { id: number; name: string; title: string; artist: string; album: string; path: string; duration: number };
type AudioQueueState = { tracks: AudioTrack[]; currentIndex?: number; startIndex?: number };

export function AudioMiniPlayer() {
  const [queue, setQueue] = useState<AudioTrack[]>([]);
  const [currentIndex, setCurrentIndex] = useState(0);
  const [isPlaying, setIsPlaying] = useState(false);
  const [showQueue, setShowQueue] = useState(false);
  const [currentTime, setCurrentTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [stateLoaded, setStateLoaded] = useState(false);
  const audioRef = useRef<HTMLAudioElement>(null);
  const resumeTime = useRef(0);
  const lastSavedTime = useRef(0);
  const autoPlay = useRef(false);
  const closing = useRef(false);
  const currentTrack = queue[currentIndex];

  const savePlayerState = useCallback((position: number) => {
    if (!stateLoaded || closing.current) return;
    void fetch('/api/music/player-state', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ itemIds: queue.map((track) => track.id), currentIndex, position }),
    }).catch(() => {});
  }, [stateLoaded, queue, currentIndex]);

  useEffect(() => {
    let cancelled = false;
    void fetch('/api/music/player-state')
      .then((response) => response.ok ? response.json() : Promise.reject())
      .then((value: { tracks: AudioTrack[]; currentIndex: number; position: number }) => {
        if (cancelled) return;
        const tracks = Array.isArray(value.tracks) ? value.tracks : [];
        const index = Math.max(0, Math.min(value.currentIndex || 0, Math.max(0, tracks.length - 1)));
        const position = Math.max(0, value.position || 0);
        setQueue(tracks); setCurrentIndex(index); setCurrentTime(position);
        resumeTime.current = position; lastSavedTime.current = position; setStateLoaded(true);
      })
      .catch(() => { if (!cancelled) setStateLoaded(true); });
    return () => { cancelled = true; };
  }, []);

  useEffect(() => {
    const onPlay = (event: Event) => {
      const detail = (event as CustomEvent<AudioQueueState>).detail;
      if (!detail?.tracks?.length) return;
      const safeIndex = Math.max(0, Math.min(detail.currentIndex ?? detail.startIndex ?? 0, detail.tracks.length - 1));
      closing.current = false;
      setQueue(detail.tracks); setCurrentIndex(safeIndex); setCurrentTime(0);
      resumeTime.current = 0; lastSavedTime.current = 0; autoPlay.current = true;
    };
    window.addEventListener('play-audio', onPlay);
    return () => window.removeEventListener('play-audio', onPlay);
  }, []);

  useEffect(() => {
    if (!currentTrack) return;
    const player = audioRef.current;
    if (!player) return;
    const seek = () => {
      player.currentTime = resumeTime.current;
      setCurrentTime(resumeTime.current);
      if (autoPlay.current) {
        autoPlay.current = false;
        void player.play().catch(() => setIsPlaying(false));
      }
    };
    if (player.readyState >= 1) seek();
    else player.addEventListener('loadedmetadata', seek, { once: true });
    return () => player.removeEventListener('loadedmetadata', seek);
  }, [currentTrack?.id]);

  useEffect(() => {
    if (stateLoaded && !closing.current) savePlayerState(currentTime);
  }, [stateLoaded, queue, currentIndex, savePlayerState]);

  const next = (direction: number) => {
    if (queue.length < 2) return;
    const nextIndex = (currentIndex + direction + queue.length) % queue.length;
    resumeTime.current = 0; lastSavedTime.current = 0; setCurrentTime(0);
    autoPlay.current = isPlaying; setCurrentIndex(nextIndex);
  };
  const onTimeUpdate = () => {
    const player = audioRef.current;
    if (!player) return;
    setCurrentTime(player.currentTime); setDuration(player.duration || 0);
    if (Math.abs(player.currentTime - lastSavedTime.current) >= 5 || player.paused) {
      lastSavedTime.current = player.currentTime;
      savePlayerState(player.currentTime);
    }
  };
  const onEnded = () => {
    if (currentIndex + 1 < queue.length) {
      autoPlay.current = true; resumeTime.current = 0; lastSavedTime.current = 0;
      setCurrentTime(0); setCurrentIndex(currentIndex + 1);
    } else {
      setIsPlaying(false); setCurrentTime(0); savePlayerState(0);
    }
  };
  const closePlayer = () => {
    closing.current = true;
    audioRef.current?.pause();
    resumeTime.current = 0; lastSavedTime.current = 0; autoPlay.current = false;
    setIsPlaying(false); setShowQueue(false); setCurrentTime(0); setDuration(0);
    setCurrentIndex(0); setQueue([]);
    void fetch('/api/music/player-state', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ itemIds: [], currentIndex: 0, position: 0 }),
    }).catch(() => {});
  };

  if (!currentTrack) return null;
  return (
    <aside className="audio-mini-player" aria-label="Mini-player de música">
      <div className="audio-mini-track">
        <img
          key={currentTrack.id}
          src={'/api/music/' + currentTrack.id + '/cover'}
          alt={'Capa do álbum ' + (currentTrack.album || 'sem identificação')}
          onError={(event) => { event.currentTarget.style.visibility = 'hidden'; }}
        />
        <div><strong>{currentTrack.title || currentTrack.name}</strong><small>{currentTrack.artist || currentTrack.album || 'Áudio local'}</small></div>
      </div>
      <div className="audio-mini-controls">
        <button onClick={() => next(-1)} aria-label="Faixa anterior" disabled={queue.length < 2}>‹‹</button>
        <audio
          key={currentTrack.id}
          ref={audioRef}
          src={'/media/' + currentTrack.id}
          controls
          onPlay={() => setIsPlaying(true)}
          onPause={() => { setIsPlaying(false); if (!closing.current) onTimeUpdate(); }}
          onTimeUpdate={onTimeUpdate}
          onLoadedMetadata={onTimeUpdate}
          onEnded={onEnded}
        />
        <button onClick={() => next(1)} aria-label="Próxima faixa" disabled={queue.length < 2}>››</button>
        <span>{Math.floor(currentTime / 60)}:{String(Math.floor(currentTime % 60)).padStart(2, '0')} / {Number.isFinite(duration) ? Math.floor(duration / 60) + ':' + String(Math.floor(duration % 60)).padStart(2, '0') : '--:--'}</span>
        <button className={showQueue ? 'active' : ''} onClick={() => setShowQueue((value) => !value)} aria-expanded={showQueue}>Fila ({queue.length})</button>
        <button className="audio-player-close" onClick={closePlayer} aria-label="Fechar player" title="Parar música e fechar player">✕</button>
      </div>
      {showQueue && (
        <ol className="audio-mini-queue">
          {queue.map((track, index) => (
            <li key={track.id + '-' + index}>
              <button className={index === currentIndex ? 'current' : ''} onClick={() => {
                resumeTime.current = 0; lastSavedTime.current = 0; setCurrentTime(0);
                autoPlay.current = true; setCurrentIndex(index);
              }}>
                <span>{track.title || track.name}</span><small>{track.artist}</small>
              </button>
            </li>
          ))}
        </ol>
      )}
    </aside>
  );
}
