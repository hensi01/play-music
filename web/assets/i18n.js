// Interface language for strings that live in JavaScript rather than in the
// DOM tree built by el(). Two layers:
//
//   * `exact` — a Portuguese sentence → Spanish sentence map. It is what el()
//     consults, and it is keyed by the visible text, so callers keep writing
//     Portuguese literals and get Spanish for free.
//   * `messages` — an id-keyed catalog with `{name}` interpolation, for strings
//     that carry a value ("{n} s", "Não foi possível…") and for the ad overlay,
//     which builds its own DOM without el().
//
// The active language comes from <html lang>, which app.js sets from the
// selected country (and therefore from the account country when signed in).
// The URL path is the fallback for the first paint, before app.js runs.

const exact = new Map(Object.entries({
  'Início': 'Inicio', 'Para você': 'Para ti', 'Adicionadas recentemente': 'Añadidas recientemente',
  'Mais ouvidas': 'Más escuchadas', 'Artistas para você': 'Artistas para ti',
  'Álbuns': 'Álbumes', 'Álbum': 'Álbum', 'Playlists': 'Listas de reproducción', 'Playlist': 'Lista de reproducción', 'Biblioteca': 'Biblioteca',
  'Sua Biblioteca': 'Tu biblioteca', 'Músicas': 'Canciones', 'Música': 'Canción', 'Faixas': 'Pistas',
  'Buscar': 'Buscar', 'Entrar': 'Iniciar sesión', 'Criar conta': 'Crear cuenta',
  'Explorar músicas': 'Explorar canciones', 'Catálogo': 'Catálogo', 'Artistas': 'Artistas', 'Artista': 'Artista', 'Curtidas': 'Me gusta',
  'Histórico': 'Historial', 'Downloads': 'Descargas', 'Minha Conta': 'Mi cuenta', 'Conta': 'Cuenta',
  'Configurações': 'Configuración', 'Sair': 'Salir', 'Nova playlist': 'Nueva lista',
  'Criar playlist': 'Crear lista', 'Sua biblioteca está vazia.': 'Tu biblioteca está vacía.',
  'Nenhuma playlist ainda': 'Todavía no hay listas', 'Entre para criar playlists': 'Inicia sesión para crear listas',
  'Nenhuma playlist ainda.': 'Todavía no hay listas.', 'Nenhuma playlist criada.': 'Todavía no has creado listas.',
  'Nenhuma música na biblioteca.': 'No hay canciones en la biblioteca.', 'Nenhum artista disponível.': 'No hay artistas disponibles.',
  'Nenhum álbum disponível.': 'No hay álbumes disponibles.', 'Nenhuma categoria ainda.': 'Todavía no hay categorías.',
  'Categorias': 'Categorías', 'Categoria': 'Categoría', 'Tudo': 'Todo', 'Tipo de pesquisa': 'Tipo de búsqueda',
  'O que você quer ouvir?': '¿Qué quieres escuchar?', 'Nada encontrado.': 'No se encontraron resultados.',
  'Voltar': 'Volver', 'Voltar para artistas': 'Volver a artistas', 'Voltar para a biblioteca': 'Volver a la biblioteca',
  'Tocar': 'Reproducir', 'Pausar': 'Pausar', 'Baixar música': 'Descargar canción',
  'Adicionar à playlist': 'Añadir a la lista', 'Copiar link': 'Copiar enlace', 'Aleatório': 'Aleatorio',
  'Fila': 'Cola', 'Próximas músicas na reprodução': 'Próximas canciones en reproducción',
  'Instalar aplicativo': 'Instalar aplicación', 'Ativar notificações': 'Activar notificaciones',
  'Desativar notificações': 'Desactivar notificaciones', 'Notificações': 'Notificaciones',
  'Servidor': 'Servidor', 'Downloads iniciados nesta conta': 'Descargas iniciadas en esta cuenta',
  'Músicas que você tocou recentemente': 'Canciones que escuchaste recientemente',
  'Entre com sua conta para criar e acessar suas playlists.': 'Inicia sesión para crear y acceder a tus listas.',
  'Você já pode ouvir todas as músicas do catálogo sem criar conta.': 'Ya puedes escuchar todas las canciones del catálogo sin crear una cuenta.',
  'O administrador precisa adicionar músicas ao catálogo.': 'El administrador debe añadir canciones al catálogo.',
  'Minha conta': 'Mi cuenta',
  'Conectado como': 'Conectado como', 'Telefone: ': 'Teléfono: ', 'Seus gostos: ': 'Tus gustos: ',
  'Fechar': 'Cerrar', 'Tela cheia': 'Pantalla completa',
  'Anterior': 'Anterior', 'Próxima': 'Siguiente', 'Retroceder 5 segundos': 'Retroceder 5 segundos',
  'Avançar 5 segundos': 'Avanzar 5 segundos', 'Repetir': 'Repetir', 'Abrir menu': 'Abrir menú',
  'Desconhecido': 'Desconocido', 'Indisponível': 'No disponible',
  'Sua conta': 'Tu cuenta', 'Carregando…': 'Cargando…', 'Carregando notificações…': 'Cargando notificaciones…',
  'Nenhuma notificação por enquanto.': 'Todavía no hay notificaciones.',
  'Não foi possível carregar as notificações.': 'No se pudieron cargar las notificaciones.',
  'Boa madrugada': 'Buenas noches', 'Bom dia': 'Buenos días', 'Boa tarde': 'Buenas tardes', 'Boa noite': 'Buenas noches',
  'Cancelar': 'Cancelar', 'Salvar': 'Guardar', 'Adicionar à fila': 'Añadir a la cola', 'Remover da fila': 'Quitar de la cola',
}))

// messages is the ad overlay and player vocabulary. Keys are stable ids so a
// copy change never silently drops a translation.
const messages = {
  'ad.sponsored': { pt: 'Anúncio patrocinado', es: 'Anuncio patrocinado' },
  'ad.publicity': { pt: 'Publicidade', es: 'Publicidad' },
  'ad.loading': { pt: 'Carregando anúncio…', es: 'Cargando anuncio…' },
  'ad.unavailable': { pt: 'Anúncio indisponível.', es: 'Anuncio no disponible.' },
  'ad.invalid': { pt: 'Anúncio inválido.', es: 'Anuncio no válido.' },
  'ad.mediaInvalid': { pt: 'Mídia inválida.', es: 'Medio no válido.' },
  'ad.secondsLeft': { pt: '{n} s', es: '{n} s' },
  'ad.learnMore': { pt: 'Saiba Mais', es: 'Más información' },
  'ad.failed': { pt: 'Não foi possível reproduzir o anúncio. Toque para tentar novamente.', es: 'No se pudo reproducir el anuncio. Toca para intentarlo de nuevo.' },
  'ad.retry': { pt: 'Tentar novamente', es: 'Intentarlo de nuevo' },
  'ad.skip': { pt: 'Pular anúncio', es: 'Saltar anuncio' },
  'ad.skipIn': { pt: 'Pular em {n} s', es: 'Saltar en {n} s' },
  'ad.alt': { pt: 'Anúncio', es: 'Anuncio' },
  'player.preparing': { pt: 'Preparando próxima música…', es: 'Preparando la próxima canción…' },
  'player.adSkipped': { pt: 'Publicidade indisponível. Continuando a reprodução.', es: 'Publicidad no disponible. Continuando la reproducción.' },
}

function pathIsSpanish() {
  if (typeof window === 'undefined') return false
  const hostCountry = window.__APP_CONFIG__?.country
  if (hostCountry) return hostCountry === 'mx' || hostCountry === 'co'
  const first = String(window.location?.pathname || '').split('/').filter(Boolean)[0]?.toLowerCase()
  return first === 'mx' || first === 'co'
}

export function isSpanish() {
  const lang = typeof document !== 'undefined' ? String(document.documentElement?.lang || '') : ''
  if (lang) return lang.toLowerCase().startsWith('es')
  return pathIsSpanish()
}

// localized is the exact-text translation el() uses. Unknown text is returned
// untouched, so Portuguese stays the source of truth for the interface.
export function localized(value) {
  const text = String(value)
  return isSpanish() ? (exact.get(text) ?? text) : text
}

// t resolves an id and interpolates {placeholders}.
export function t(key, params) {
  const entry = messages[key]
  if (!entry) return key
  const template = entry[isSpanish() ? 'es' : 'pt']
  if (!params) return template
  return template.replace(/\{(\w+)\}/g, (match, name) =>
    Object.prototype.hasOwnProperty.call(params, name) ? String(params[name]) : match)
}

// adLanguage is the language of a creative as reported by the partner, used to
// override the interface language for a specific ad (the advertiser decided
// which language the creative speaks).
export function adLanguage(language) {
  const value = String(language || '').toLowerCase()
  if (value.startsWith('es')) return 'es'
  if (value.startsWith('pt')) return 'pt'
  return isSpanish() ? 'es' : 'pt'
}

// tIn is t() with an explicit language, for per-ad strings.
export function tIn(language, key, params) {
  const entry = messages[key]
  if (!entry) return key
  const template = entry[language === 'es' ? 'es' : 'pt']
  if (!params) return template
  return template.replace(/\{(\w+)\}/g, (match, name) =>
    Object.prototype.hasOwnProperty.call(params, name) ? String(params[name]) : match)
}
