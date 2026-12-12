import {
  confirmDanger,
  confirmDialog,
  notifyError,
  notifyInfo,
  notifySuccess,
  notifyWarning,
  toast,
} from './useFeedback'

export {
  confirmDanger,
  confirmDialog,
  notifyError,
  notifyInfo,
  notifySuccess,
  notifyWarning,
  toast,
}

export function usePortalFeedback() {
  return {
    notifySuccess,
    notifyError,
    notifyWarning,
    notifyInfo,
    confirmDanger,
    confirmDialog,
    toast,
  }
}
